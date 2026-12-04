package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"github.com/sirupsen/logrus"
	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"

	"inventory/backend/internal/auth"
	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/keycloak"
	"inventory/backend/internal/oidc"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/services"
)

const (
	mfaChallengeTTL  = 5 * time.Minute
	mfaEnrollmentTTL = 10 * time.Minute
	mfaMaxAttempts   = 5
)

type AuthHandler struct {
	cfg      *config.Config
	kc       *keycloak.Client
	users    repository.UserRepository
	mfa      repository.UserMFARepository
	identity *services.IdentityService
	oidc     *oidc.Provider
	now      func() time.Time
}

func NewAuthHandler(cfg *config.Config, kc *keycloak.Client, users repository.UserRepository, mfa repository.UserMFARepository, identity *services.IdentityService, oidcProvider *oidc.Provider) *AuthHandler {
	return &AuthHandler{cfg: cfg, kc: kc, users: users, mfa: mfa, identity: identity, oidc: oidcProvider, now: time.Now}
}

type loginRequest struct {
	Identifier string `json:"identifier"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	OTP        string `json:"otp"`
}

func (r loginRequest) identifier() string {
	if strings.TrimSpace(r.Identifier) != "" {
		return strings.TrimSpace(r.Identifier)
	}
	return strings.TrimSpace(r.Username)
}

type mfaLoginRequest struct {
	Challenge string `json:"challenge"`
	Code      string `json:"code"`
}

type registerRequest struct {
	Username    string `json:"username"`
	Role        string `json:"role"`
	FirstName   string `json:"firstName"`
	LastName    string `json:"lastName"`
	Email       string `json:"email"`
	PhoneNumber string `json:"phoneNumber"`
	Address     string `json:"address"`
}

type forgotPasswordRequest struct {
	Email string `json:"email"`
}

type mfaCodeRequest struct {
	Code     string `json:"code"`
	Password string `json:"password,omitempty"`
	Label    string `json:"label,omitempty"`
}

type mfaEnrollment struct {
	Secret    string `json:"secret"`
	RawSecret string `json:"rawSecret"`
}

type mfaChallenge struct {
	UserID                uint   `json:"userId"`
	KeycloakSub           string `json:"keycloakSub"`
	EncryptedRefreshToken string `json:"encryptedRefreshToken"`
	Attempts              int    `json:"attempts"`
}

type sessionResponse struct {
	CSRFToken        string       `json:"csrfToken"`
	User             *domain.User `json:"user"`
	Permissions      []string     `json:"permissions"`
	ExpiresIn        int          `json:"expiresIn"`
	MFAEnabled       bool         `json:"mfaEnabled"`
	MFARequired      bool         `json:"mfaRequired,omitempty"`
	MFASetupRequired bool         `json:"mfaSetupRequired,omitempty"`
	Challenge        string       `json:"challenge,omitempty"`
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		authError(c, http.StatusBadRequest, "Invalid request payload")
		return
	}
	identifier := req.identifier()
	if identifier == "" || req.Password == "" {
		authError(c, http.StatusBadRequest, "Enter your email or username and password")
		return
	}
	if h.kc == nil || !h.kc.Configured() {
		authError(c, http.StatusServiceUnavailable, "Identity provider is not configured")
		return
	}

	// Keycloak OTP is checked by Keycloak itself. Ask for the code before the
	// password grant when the identity has an authenticator registered.
	keycloakOTP := false
	if kcUser := h.findKeycloakUser(c.Request.Context(), identifier); kcUser != nil {
		if hasOTP, otpErr := h.kc.HasOTP(c.Request.Context(), kcUser.ID); otpErr == nil {
			keycloakOTP = hasOTP
		} else {
			logrus.WithError(otpErr).Warn("could not inspect Keycloak OTP credentials")
		}
	}
	if keycloakOTP && strings.TrimSpace(req.OTP) == "" {
		c.JSON(http.StatusOK, gin.H{"mfaRequired": true, "twoStep": true})
		return
	}

	token, err := h.kc.Login(c.Request.Context(), identifier, req.Password, req.OTP)
	if err != nil {
		h.handleKeycloakLoginError(c, err)
		return
	}

	claims, err := h.resolveClaims(c.Request.Context(), token.AccessToken)
	if err != nil {
		logrus.WithError(err).Error("failed to resolve Keycloak identity")
		authError(c, http.StatusBadGateway, "Identity provider returned an invalid token")
		return
	}

	user, err := h.identity.Resolve(c.Request.Context(), services.IdentityClaims{
		Subject:           claims.Subject,
		PreferredUsername: claims.PreferredUsername,
		Email:             claims.Email,
		GivenName:         claims.GivenName,
		FamilyName:        claims.FamilyName,
		RealmRoles:        claims.RealmAccess.Roles,
	})
	if err != nil {
		logrus.WithError(err).Error("failed to map Keycloak identity to a local user")
		authError(c, http.StatusInternalServerError, "Could not resolve your account")
		return
	}
	if !user.EmailVerified {
		user.EmailVerified = true
		if updateErr := h.users.UpdateUser(user); updateErr != nil {
			logrus.WithError(updateErr).Warn("could not record verified Keycloak email")
		}
	}
	if !user.IsActive {
		authError(c, http.StatusForbidden, "Your account is pending administrator approval.")
		return
	}

	mfaRecord, err := h.mfa.GetByUserID(user.ID)
	if err != nil {
		authError(c, http.StatusInternalServerError, "Could not check your security settings")
		return
	}
	mfaEnabled := mfaRecord != nil && mfaRecord.Enabled

	if keycloakOTP {
		h.issueSession(c, user, claims.Subject, token.RefreshToken, true)
		return
	}

	if mfaEnabled && req.OTP != "" {
		ok, verifyErr := h.verifyMFA(user.ID, req.OTP)
		if verifyErr != nil {
			authError(c, http.StatusInternalServerError, "Could not verify your authentication code")
			return
		}
		if !ok {
			authError(c, http.StatusUnauthorized, "Invalid authentication code")
			return
		}
		h.issueSession(c, user, claims.Subject, token.RefreshToken, mfaEnabled)
		return
	}

	if mfaEnabled {
		h.startMFAChallenge(c, user, claims.Subject, token.RefreshToken)
		return
	}

	h.issueSession(c, user, claims.Subject, token.RefreshToken, false)
}

func (h *AuthHandler) findKeycloakUser(ctx context.Context, identifier string) *keycloak.UserRepresentation {
	if h.kc == nil || !h.kc.Configured() {
		return nil
	}
	if strings.Contains(identifier, "@") {
		user, _ := h.kc.FindUserByEmail(ctx, identifier)
		return user
	}
	user, _ := h.kc.FindUserByUsername(ctx, identifier)
	return user
}

func (h *AuthHandler) startMFAChallenge(c *gin.Context, user *domain.User, subject, refreshToken string) {
	encryptedRefresh, err := auth.EncryptSecret(h.sessionSecret(), refreshToken)
	if err != nil {
		authError(c, http.StatusInternalServerError, "Could not start the authentication challenge")
		return
	}
	challenge, err := randomToken(32)
	if err != nil {
		authError(c, http.StatusInternalServerError, "Could not start the authentication challenge")
		return
	}
	record := mfaChallenge{
		UserID:                user.ID,
		KeycloakSub:           subject,
		EncryptedRefreshToken: encryptedRefresh,
	}
	if err := h.storeChallenge(challenge, record); err != nil {
		authError(c, http.StatusServiceUnavailable, "Session store unavailable")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"mfaRequired": true,
		"challenge":   challenge,
		"expiresIn":   int(mfaChallengeTTL.Seconds()),
	})
}

func (h *AuthHandler) LoginMFA(c *gin.Context) {
	var req mfaLoginRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Challenge) == "" || strings.TrimSpace(req.Code) == "" {
		authError(c, http.StatusBadRequest, "Enter the 6-digit code from your authenticator app")
		return
	}

	key := challengeKey(req.Challenge)
	var record mfaChallenge
	found, err := getJSON(key, &record)
	if err != nil {
		authError(c, http.StatusServiceUnavailable, "Session store unavailable")
		return
	}
	if !found {
		authError(c, http.StatusUnauthorized, "This sign-in challenge has expired. Please sign in again.")
		return
	}
	if record.Attempts >= mfaMaxAttempts {
		_ = deleteKey(key)
		authError(c, http.StatusUnauthorized, "Too many attempts. Please sign in again.")
		return
	}

	user, err := h.users.GetUserByID(fmt.Sprintf("%d", record.UserID))
	if err != nil || user == nil {
		_ = deleteKey(key)
		authError(c, http.StatusUnauthorized, "This sign-in challenge is no longer valid.")
		return
	}
	if !user.IsActive {
		_ = deleteKey(key)
		authError(c, http.StatusForbidden, "Your account is pending administrator approval.")
		return
	}

	ok, err := h.verifyMFA(user.ID, strings.TrimSpace(req.Code))
	if err != nil {
		authError(c, http.StatusInternalServerError, "Could not verify your authentication code")
		return
	}
	if !ok {
		record.Attempts++
		_ = setJSON(key, record, mfaChallengeTTL)
		authError(c, http.StatusUnauthorized, "Invalid authentication code")
		return
	}

	_ = deleteKey(key)
	h.migrateLegacyMFA(c.Request.Context(), user)
	h.issueSessionWithEncryptedRefresh(c, user, record.KeycloakSub, record.EncryptedRefreshToken, true)
}

// migrateLegacyMFA moves an app-owned authenticator into Keycloak after the
// member has proved the code. The next sign-in is then fully Keycloak-native.
func (h *AuthHandler) migrateLegacyMFA(ctx context.Context, user *domain.User) {
	if user == nil || user.KeycloakSub == "" || h.kc == nil || !h.kc.Configured() {
		return
	}
	record, err := h.mfa.GetByUserID(user.ID)
	if err != nil || record == nil || !record.Enabled {
		return
	}
	encoded, err := auth.DecryptSecret(h.sessionSecret(), record.Secret)
	if err != nil {
		return
	}
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(encoded)
	if err != nil {
		return
	}
	if err := h.kc.AddOTP(ctx, user.KeycloakSub, string(raw), "Quantify authenticator"); err != nil {
		logrus.WithError(err).Warn("could not migrate legacy authenticator to Keycloak")
		return
	}
	_ = h.mfa.DeleteByUserID(user.ID)
}

type oidcExchangeRequest struct {
	Code         string `json:"code"`
	CodeVerifier string `json:"codeVerifier"`
	RedirectURI  string `json:"redirectUri"`
}

// ExchangeOIDC godoc
// @Summary Exchange an OIDC authorization code with PKCE for an app session
// @Tags auth
// @Accept json
// @Produce json
// @Param request body oidcExchangeRequest true "Authorization code and PKCE verifier"
// @Success 200 {object} sessionResponse
// @Success 200 {object} map[string]interface{} "MFA challenge"
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 401 {object} map[string]interface{} "Unauthorized"
// @Failure 403 {object} map[string]interface{} "Forbidden"
// @Router /auth/oidc/exchange [post]
func (h *AuthHandler) ExchangeOIDC(c *gin.Context) {
	var req oidcExchangeRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Code) == "" || strings.TrimSpace(req.CodeVerifier) == "" {
		authError(c, http.StatusBadRequest, "Authorization code and PKCE verifier are required")
		return
	}
	if h.oidc == nil || !h.oidc.Configured() {
		authError(c, http.StatusServiceUnavailable, "OIDC authorization code flow is not configured")
		return
	}
	if strings.TrimSpace(req.RedirectURI) == "" && (h.cfg == nil || strings.TrimSpace(h.cfg.OIDCRedirectURL) == "") {
		authError(c, http.StatusBadRequest, "redirectUri is required")
		return
	}
	claims, token, err := h.oidc.ExchangeCode(c.Request.Context(), req.Code, req.CodeVerifier, req.RedirectURI)
	if err != nil {
		logrus.WithError(err).Warn("OIDC code exchange failed")
		authError(c, http.StatusUnauthorized, "Authorization code is invalid or expired")
		return
	}
	user, err := h.identity.Resolve(c.Request.Context(), services.IdentityClaims{
		Subject:           claims.Subject,
		PreferredUsername: claims.PreferredUsername,
		Email:             claims.Email,
		GivenName:         claims.GivenName,
		FamilyName:        claims.FamilyName,
		RealmRoles:        claims.RealmRoles,
	})
	if err != nil {
		authError(c, http.StatusUnauthorized, "Could not resolve the authenticated account")
		return
	}
	if !user.EmailVerified {
		user.EmailVerified = true
		if updateErr := h.users.UpdateUser(user); updateErr != nil {
			logrus.WithError(updateErr).Warn("could not record verified Keycloak email")
		}
	}
	if !user.IsActive {
		authError(c, http.StatusForbidden, "Your account is pending administrator approval.")
		return
	}
	mfaRecord, err := h.mfa.GetByUserID(user.ID)
	if err != nil {
		authError(c, http.StatusInternalServerError, "Could not check your security settings")
		return
	}
	keycloakOTP := false
	if user.KeycloakSub != "" && h.kc != nil && h.kc.Configured() {
		if hasOTP, otpErr := h.kc.HasOTP(c.Request.Context(), user.KeycloakSub); otpErr == nil {
			keycloakOTP = hasOTP
		}
	}
	if keycloakOTP {
		// The authorization-code flow has already satisfied Keycloak OTP.
		h.issueSession(c, user, claims.Subject, token.RefreshToken, true)
		return
	}
	if mfaRecord != nil && mfaRecord.Enabled {
		h.startMFAChallenge(c, user, claims.Subject, token.RefreshToken)
		return
	}
	h.issueSession(c, user, claims.Subject, token.RefreshToken, false)
}

func (h *AuthHandler) Register(c *gin.Context) {
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		authError(c, http.StatusBadRequest, "Invalid request payload")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	req.PhoneNumber = strings.TrimSpace(req.PhoneNumber)
	req.Role = strings.TrimSpace(req.Role)
	if req.Role == "" {
		req.Role = "Staff"
	}
	if req.Username == "" || req.Email == "" || req.PhoneNumber == "" {
		authError(c, http.StatusBadRequest, "Username, email, and phone number are required")
		return
	}
	if len(req.Username) < 3 || len(req.Username) > 50 {
		authError(c, http.StatusBadRequest, "Username must be between 3 and 50 characters")
		return
	}
	if h.kc == nil || !h.kc.Configured() {
		authError(c, http.StatusServiceUnavailable, "Identity provider is not configured")
		return
	}

	isFirstUser := !h.identity.HasHumanAdmin()
	if isFirstUser {
		req.Role = "Admin"
	} else if req.Role != "Staff" && req.Role != "Customer" {
		authError(c, http.StatusForbidden, "That role can only be assigned by an administrator")
		return
	}

	if existing, _ := h.users.GetUserByUsername(req.Username); existing != nil {
		authError(c, http.StatusConflict, "That username is already in use")
		return
	}
	if existing, _ := h.users.GetUserByEmail(req.Email); existing != nil {
		authError(c, http.StatusConflict, "That email is already in use")
		return
	}
	if existing, _ := h.kc.FindUserByUsername(c.Request.Context(), req.Username); existing != nil {
		authError(c, http.StatusConflict, "That username is already in use")
		return
	}
	if existing, _ := h.kc.FindUserByEmail(c.Request.Context(), req.Email); existing != nil {
		authError(c, http.StatusConflict, "That email is already in use")
		return
	}

	local, err := h.identity.StartVerifiedRegistration(c.Request.Context(), services.CreateIdentityInput{
		Username:    req.Username,
		Email:       req.Email,
		FirstName:   req.FirstName,
		LastName:    req.LastName,
		PhoneNumber: req.PhoneNumber,
		Address:     req.Address,
		Role:        req.Role,
		Active:      isFirstUser,
	}, strings.TrimRight(h.cfg.AppPublicURL, "/")+"/login?verified=1")
	if err != nil {
		h.handleKeycloakRegistrationError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"user":             local,
		"requiresApproval": !local.IsActive,
		"message":          registrationMessage(local.IsActive),
	})
}

func (h *AuthHandler) ForgotPassword(c *gin.Context) {
	var req forgotPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		authError(c, http.StatusBadRequest, "Invalid request payload")
		return
	}
	email := strings.TrimSpace(strings.ToLower(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		authError(c, http.StatusBadRequest, "Enter a valid email address")
		return
	}

	c.JSON(http.StatusAccepted, gin.H{"message": "If an account exists for that address, a reset link is on its way."})
	if h.kc == nil || !h.kc.Configured() {
		return
	}

	kcUser, err := h.kc.FindUserByEmail(c.Request.Context(), email)
	if err != nil {
		logrus.WithError(err).Warn("password reset lookup failed")
		return
	}
	if kcUser == nil || !kcUser.Enabled {
		return
	}

	redirect := strings.TrimRight(h.cfg.AppPublicURL, "/") + "/login?reset=1"
	if !kcUser.EmailVerified {
		// An unverified identity has never chosen a password. The verification
		// link continues through UPDATE_PASSWORD and back to sign-in.
		if err := h.kc.SendVerifyEmail(c.Request.Context(), kcUser.ID, h.kc.BackendClientID(), strings.TrimRight(h.cfg.AppPublicURL, "/")+"/login?verified=1", 24*60*60); err != nil {
			logrus.WithError(err).Warn("could not send verification email")
		}
		return
	}
	if err := h.kc.SendActionsEmail(c.Request.Context(), kcUser.ID, []string{"UPDATE_PASSWORD"}, h.kc.BackendClientID(), redirect, 15*60); err != nil {
		logrus.WithError(err).Warn("could not send Keycloak password reset email")
	}
}

func (h *AuthHandler) ResetPassword(c *gin.Context) {
	// Passwords are set by Keycloak's single-use UPDATE_PASSWORD action page.
	// The app no longer accepts a password or reset token.
	c.JSON(http.StatusGone, gin.H{
		"error": "Password resets are completed through the secure link sent by Keycloak.",
	})
}

func (h *AuthHandler) MFAStatus(c *gin.Context) {
	userID, ok := authUserID(c)
	if !ok {
		authError(c, http.StatusUnauthorized, "Authentication required")
		return
	}
	user, err := h.users.GetUserByID(fmt.Sprintf("%d", userID))
	if err != nil || user == nil {
		authError(c, http.StatusUnauthorized, "User not found")
		return
	}
	enabled := false
	if user.KeycloakSub != "" && h.kc != nil && h.kc.Configured() {
		if hasOTP, kcErr := h.kc.HasOTP(c.Request.Context(), user.KeycloakSub); kcErr == nil {
			enabled = hasOTP
		}
	}
	if !enabled {
		// Legacy app-owned MFA remains readable during migration.
		if record, mfaErr := h.mfa.GetByUserID(userID); mfaErr == nil && record != nil && record.Enabled {
			enabled = true
		}
	}
	c.JSON(http.StatusOK, gin.H{"enabled": enabled})
}

func (h *AuthHandler) MFASetup(c *gin.Context) {
	userID, ok := authUserID(c)
	if !ok {
		authError(c, http.StatusUnauthorized, "Authentication required")
		return
	}
	user, err := h.users.GetUserByID(fmt.Sprintf("%d", userID))
	if err != nil || user == nil {
		authError(c, http.StatusUnauthorized, "User not found")
		return
	}
	if user.KeycloakSub == "" || h.kc == nil || !h.kc.Configured() {
		authError(c, http.StatusServiceUnavailable, "Identity provider is not configured")
		return
	}
	if hasOTP, kcErr := h.kc.HasOTP(c.Request.Context(), user.KeycloakSub); kcErr != nil {
		authError(c, http.StatusBadGateway, "Could not read your security settings")
		return
	} else if hasOTP {
		authError(c, http.StatusConflict, "Two-factor authentication is already enabled")
		return
	}

	account := strings.TrimSpace(user.Email)
	if account == "" {
		account = user.Username
	}
	// Keycloak stores the raw shared key and HMACs its UTF-8 bytes. Keep that
	// raw value ASCII so JSON transport cannot alter it; the QR/manual key is
	// the base32 encoding of the same bytes.
	rawSecret, err := randomBase32Secret(20)
	if err != nil {
		authError(c, http.StatusInternalServerError, "Could not create an authenticator secret")
		return
	}
	encodedSecret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte(rawSecret))
	encrypted, err := auth.EncryptSecret(h.sessionSecret(), rawSecret)
	if err != nil {
		authError(c, http.StatusInternalServerError, "Could not protect the authenticator secret")
		return
	}
	if err := setJSON(mfaEnrollmentKey(userID), mfaEnrollment{Secret: encodedSecret, RawSecret: encrypted}, mfaEnrollmentTTL); err != nil {
		authError(c, http.StatusServiceUnavailable, "Session store unavailable")
		return
	}

	otpauthURL := fmt.Sprintf("otpauth://totp/Quantify:%s?secret=%s&issuer=Quantify&algorithm=SHA1&digits=6&period=30",
		url.QueryEscape(account), url.QueryEscape(encodedSecret))
	png, err := qrcode.Encode(otpauthURL, qrcode.Medium, 256)
	if err != nil {
		authError(c, http.StatusInternalServerError, "Could not render the authenticator QR code")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"secret":     encodedSecret,
		"otpauthUrl": otpauthURL,
		"qrCode":     "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
	})
}

func (h *AuthHandler) MFAEnable(c *gin.Context) {
	var req mfaCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Code) == "" {
		authError(c, http.StatusBadRequest, "Enter the code from your authenticator app")
		return
	}
	userID, ok := authUserID(c)
	if !ok {
		authError(c, http.StatusUnauthorized, "Authentication required")
		return
	}
	var pending mfaEnrollment
	found, err := getJSON(mfaEnrollmentKey(userID), &pending)
	if err != nil {
		authError(c, http.StatusServiceUnavailable, "Session store unavailable")
		return
	}
	if !found {
		authError(c, http.StatusBadRequest, "Start authenticator setup first")
		return
	}
	if !totp.Validate(strings.TrimSpace(req.Code), pending.Secret) {
		authError(c, http.StatusBadRequest, "That code is not valid. Check your device clock and try again.")
		return
	}
	rawSecret, err := auth.DecryptSecret(h.sessionSecret(), pending.RawSecret)
	if err != nil {
		authError(c, http.StatusInternalServerError, "Could not read the authenticator secret")
		return
	}
	user, err := h.users.GetUserByID(fmt.Sprintf("%d", userID))
	if err != nil || user == nil || user.KeycloakSub == "" || h.kc == nil || !h.kc.Configured() {
		authError(c, http.StatusServiceUnavailable, "Identity provider account is not linked")
		return
	}
	if hasOTP, kcErr := h.kc.HasOTP(c.Request.Context(), user.KeycloakSub); kcErr != nil {
		authError(c, http.StatusBadGateway, "Could not read the identity provider credentials")
		return
	} else if hasOTP {
		authError(c, http.StatusConflict, "Two-factor authentication is already enabled")
		return
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = "Quantify authenticator"
	}
	if err := h.kc.AddOTP(c.Request.Context(), user.KeycloakSub, rawSecret, label); err != nil {
		authError(c, http.StatusBadGateway, "Could not save the authenticator in Keycloak")
		return
	}
	_ = deleteKey(mfaEnrollmentKey(userID))
	_ = h.mfa.DeleteByUserID(userID) // migrate a legacy local credential
	if sessionID := auth.OpaqueSessionIDFromRequest(c); sessionID != "" {
		if session, err := auth.GetOpaqueSession(sessionID, h.sessionSecret()); err == nil && session != nil {
			session.MFASetupRequired = false
			_ = auth.ExtendOpaqueSession(sessionID, *session, auth.SessionTTL, h.sessionSecret())
		}
	}
	c.JSON(http.StatusOK, gin.H{"enabled": true, "recoveryCodes": []string{}})
}

func (h *AuthHandler) MFADisable(c *gin.Context) {
	var req mfaCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Code) == "" {
		authError(c, http.StatusBadRequest, "Enter your password and current authenticator code")
		return
	}
	userID, ok := authUserID(c)
	if !ok {
		authError(c, http.StatusUnauthorized, "Authentication required")
		return
	}
	user, err := h.users.GetUserByID(fmt.Sprintf("%d", userID))
	if err != nil || user == nil {
		authError(c, http.StatusUnauthorized, "User not found")
		return
	}
	if h.mfaRequiredForRole(user.Role.Name) {
		authError(c, http.StatusConflict, "Two-factor authentication is required for this role")
		return
	}
	if user.KeycloakSub != "" && h.kc != nil && h.kc.Configured() {
		credentials, err := h.kc.GetCredentials(c.Request.Context(), user.KeycloakSub)
		if err != nil {
			authError(c, http.StatusBadGateway, "Could not read Keycloak credentials")
			return
		}
		hasOTP := false
		for _, credential := range credentials {
			if credential.Type == "otp" {
				hasOTP = true
				break
			}
		}
		if hasOTP {
			if strings.TrimSpace(req.Password) == "" {
				authError(c, http.StatusBadRequest, "Current password is required")
				return
			}
			token, loginErr := h.kc.Login(c.Request.Context(), user.Email, req.Password, strings.TrimSpace(req.Code))
			if loginErr != nil {
				authError(c, http.StatusUnauthorized, "Invalid password or authentication code")
				return
			}
			_ = h.kc.Logout(c.Request.Context(), token.RefreshToken)
			for _, credential := range credentials {
				if credential.Type == "otp" {
					if err := h.kc.RemoveCredential(c.Request.Context(), user.KeycloakSub, credential.ID); err != nil {
						authError(c, http.StatusBadGateway, "Could not remove the Keycloak authenticator")
						return
					}
				}
			}
			_ = h.mfa.DeleteByUserID(userID)
			c.JSON(http.StatusOK, gin.H{"enabled": false})
			return
		}
	}
	// Legacy app-owned MFA fallback during migration.
	ok, err = h.verifyMFA(userID, strings.TrimSpace(req.Code))
	if err != nil {
		authError(c, http.StatusInternalServerError, "Could not verify your authentication code")
		return
	}
	if !ok {
		authError(c, http.StatusUnauthorized, "Invalid authentication code")
		return
	}
	if err := h.mfa.DeleteByUserID(userID); err != nil {
		authError(c, http.StatusInternalServerError, "Could not disable two-factor authentication")
		return
	}
	c.JSON(http.StatusOK, gin.H{"enabled": false})
}

func (h *AuthHandler) Refresh(c *gin.Context) {
	sessionID := auth.OpaqueSessionIDFromRequest(c)
	if sessionID == "" {
		authError(c, http.StatusUnauthorized, "Session required")
		return
	}
	session, err := auth.GetOpaqueSession(sessionID, h.sessionSecret())
	if err != nil {
		authError(c, http.StatusServiceUnavailable, "Session store unavailable")
		return
	}
	if session == nil {
		authError(c, http.StatusUnauthorized, "Session expired")
		return
	}

	if session.EncryptedRefreshToken != "" && h.kc != nil {
		refreshToken, err := auth.DecryptSecret(h.sessionSecret(), session.EncryptedRefreshToken)
		if err != nil {
			_ = auth.DeleteOpaqueSession(sessionID, h.sessionSecret())
			auth.ClearSessionCookies(c, h.secureCookies())
			authError(c, http.StatusUnauthorized, "Session expired")
			return
		}
		token, err := h.kc.Refresh(c.Request.Context(), refreshToken)
		if err != nil {
			_ = auth.DeleteOpaqueSession(sessionID, h.sessionSecret())
			auth.ClearSessionCookies(c, h.secureCookies())
			authError(c, http.StatusUnauthorized, "Session expired")
			return
		}
		encrypted, _ := auth.EncryptSecret(h.sessionSecret(), token.RefreshToken)
		session.EncryptedRefreshToken = encrypted
	}

	csrfToken, err := auth.GenerateCSRFToken(session.UserID)
	if err != nil {
		authError(c, http.StatusServiceUnavailable, "Session store unavailable")
		return
	}
	newID, err := auth.RotateOpaqueSession(sessionID, *session, auth.SessionTTL, h.sessionSecret())
	if err != nil {
		authError(c, http.StatusServiceUnavailable, "Session store unavailable")
		return
	}
	auth.SetOpaqueSessionCookies(c, newID, csrfToken, auth.SessionTTL, h.secureCookies())
	c.JSON(http.StatusOK, gin.H{
		"csrfToken": csrfToken,
		"expiresIn": int(auth.SessionTTL.Seconds()),
	})
}

func (h *AuthHandler) Logout(c *gin.Context) {
	sessionID := auth.OpaqueSessionIDFromRequest(c)
	if sessionID != "" {
		if session, err := auth.GetOpaqueSession(sessionID, h.sessionSecret()); err == nil && session != nil {
			if session.EncryptedRefreshToken != "" && h.kc != nil {
				if refreshToken, decErr := auth.DecryptSecret(h.sessionSecret(), session.EncryptedRefreshToken); decErr == nil {
					_ = h.kc.Logout(c.Request.Context(), refreshToken)
				}
			}
			_ = auth.DeleteOpaqueSession(sessionID, h.sessionSecret())
		}
	}
	if csrfToken := auth.CSRFTokenFromRequest(c); csrfToken != "" {
		_ = auth.InvalidateCSRFToken(csrfToken)
	}
	auth.ClearSessionCookies(c, h.secureCookies())
	c.JSON(http.StatusOK, gin.H{"message": "Logout successful"})
}

func (h *AuthHandler) issueSession(c *gin.Context, user *domain.User, keycloakSub, refreshToken string, mfaEnabled bool) {
	encrypted := ""
	if refreshToken != "" {
		encrypted, _ = auth.EncryptSecret(h.sessionSecret(), refreshToken)
	}
	h.issueSessionWithEncryptedRefresh(c, user, keycloakSub, encrypted, mfaEnabled)
}

func (h *AuthHandler) issueSessionWithEncryptedRefresh(c *gin.Context, user *domain.User, keycloakSub, encryptedRefresh string, mfaEnabled bool) {
	now := h.now()
	user.LastLoginAt = &now
	user.IdentityProvider = "keycloak"
	if err := h.users.UpdateUser(user); err != nil {
		logrus.WithError(err).Warn("failed to record successful login")
	}
	session := auth.OpaqueSession{
		UserID:                user.ID,
		Role:                  user.Role.Name,
		KeycloakSub:           keycloakSub,
		EncryptedRefreshToken: encryptedRefresh,
	}
	if session.Role == "" {
		session.Role = user.RoleName
	}
	setupRequired := !mfaEnabled && h.mfaRequiredForRole(session.Role)
	session.MFASetupRequired = setupRequired
	sessionID, err := auth.CreateOpaqueSession(session, auth.SessionTTL, h.sessionSecret())
	if err != nil {
		authError(c, http.StatusServiceUnavailable, "Session store unavailable")
		return
	}
	csrfToken, err := auth.GenerateCSRFToken(user.ID)
	if err != nil {
		_ = auth.DeleteOpaqueSession(sessionID, h.sessionSecret())
		authError(c, http.StatusServiceUnavailable, "Session store unavailable")
		return
	}
	auth.SetOpaqueSessionCookies(c, sessionID, csrfToken, auth.SessionTTL, h.secureCookies())
	c.JSON(http.StatusOK, sessionResponse{
		CSRFToken:        csrfToken,
		User:             user,
		Permissions:      permissionsFor(user),
		ExpiresIn:        int(auth.SessionTTL.Seconds()),
		MFAEnabled:       mfaEnabled,
		MFASetupRequired: setupRequired,
	})
}

func (h *AuthHandler) mfaRequiredForRole(role string) bool {
	if h.cfg == nil {
		return false
	}
	for _, enforced := range h.cfg.MFAEnforcedRoles {
		if strings.EqualFold(strings.TrimSpace(enforced), strings.TrimSpace(role)) {
			return true
		}
	}
	return false
}

func (h *AuthHandler) resolveClaims(ctx context.Context, accessToken string) (*keycloak.Claims, error) {
	claims, err := h.kc.UserInfo(ctx, accessToken)
	if err != nil {
		fallback, decodeErr := keycloak.ClaimsFromAccessToken(accessToken)
		if decodeErr == nil && fallback.Subject != "" {
			return fallback, nil
		}
		return nil, err
	}

	if claims.PreferredUsername == "" || claims.Email == "" {
		if profile, profileErr := h.kc.GetUser(ctx, claims.Subject); profileErr == nil && profile != nil {
			claims.PreferredUsername = profile.Username
			claims.Email = profile.Email
			claims.GivenName = profile.FirstName
			claims.FamilyName = profile.LastName
		}
	}
	return claims, nil
}

func (h *AuthHandler) verifyMFA(userID uint, code string) (bool, error) {
	record, err := h.mfa.GetByUserID(userID)
	if err != nil || record == nil || !record.Enabled {
		return false, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return false, nil
	}
	secret, err := auth.DecryptSecret(h.sessionSecret(), record.Secret)
	if err != nil {
		return false, err
	}
	valid, err := totp.ValidateCustom(code, secret, h.now(), totp.ValidateOpts{
		Period:    30,
		Skew:      1,
		Digits:    otp.DigitsSix,
		Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		return false, err
	}
	if valid {
		now := h.now()
		record.LastUsedAt = &now
		_ = h.mfa.Save(record)
		return true, nil
	}

	var hashes []string
	if json.Unmarshal([]byte(record.RecoveryCodes), &hashes) != nil {
		return false, nil
	}
	for i, hash := range hashes {
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(code)) == nil {
			hashes = append(hashes[:i], hashes[i+1:]...)
			encoded, _ := json.Marshal(hashes)
			record.RecoveryCodes = string(encoded)
			_ = h.mfa.Save(record)
			return true, nil
		}
	}
	return false, nil
}

func (h *AuthHandler) storeChallenge(token string, record mfaChallenge) error {
	return setJSON(challengeKey(token), record, mfaChallengeTTL)
}

func (h *AuthHandler) handleKeycloakLoginError(c *gin.Context, err error) {
	var apiErr *keycloak.APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.StatusCode == http.StatusTooManyRequests:
			c.Header("Retry-After", "60")
			authError(c, http.StatusTooManyRequests, "Too many sign-in attempts. Please wait and try again.")
		case apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusBadRequest:
			authError(c, http.StatusUnauthorized, "Invalid email/username or password.")
		case apiErr.StatusCode == http.StatusServiceUnavailable:
			authError(c, http.StatusServiceUnavailable, "Identity provider is not configured")
		default:
			logrus.WithError(err).Warn("Keycloak login failed")
			authError(c, http.StatusServiceUnavailable, "Sign-in is temporarily unavailable. Please try again.")
		}
		return
	}
	logrus.WithError(err).Warn("Keycloak login failed")
	authError(c, http.StatusServiceUnavailable, "Sign-in is temporarily unavailable. Please try again.")
}

func (h *AuthHandler) handleKeycloakRegistrationError(c *gin.Context, err error) {
	var apiErr *keycloak.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusConflict:
			authError(c, http.StatusConflict, "That username or email is already registered")
			return
		case http.StatusBadRequest:
			message := apiErr.Description
			if message == "" {
				message = "The identity provider rejected the account details"
			}
			authError(c, http.StatusBadRequest, message)
			return
		case http.StatusServiceUnavailable:
			authError(c, http.StatusServiceUnavailable, "Identity provider is not configured")
			return
		}
	}
	logrus.WithError(err).Error("Keycloak registration failed")
	authError(c, http.StatusBadGateway, "Could not create your account. Please try again.")
}

func (h *AuthHandler) secureCookies() bool {
	return auth.SecureCookies(h.cfg.AppEnv)
}

func (h *AuthHandler) sessionSecret() string {
	return h.cfg.SessionKey()
}

func permissionsFor(user *domain.User) []string {
	permissions := make([]string, 0, len(user.Role.Permissions))
	for _, permission := range user.Role.Permissions {
		permissions = append(permissions, permission.Name)
	}
	return permissions
}

func authUserID(c *gin.Context) (uint, bool) {
	value, exists := c.Get("user_id")
	if !exists {
		return 0, false
	}
	id, ok := value.(uint)
	return id, ok
}

func validatePassword(password, username, email string) error {
	if len(password) < 12 {
		return errors.New("Password must be at least 12 characters")
	}
	lower := strings.ToLower(password)
	if username != "" && lower == strings.ToLower(username) {
		return errors.New("Password must not be your username")
	}
	if email != "" && lower == strings.ToLower(email) {
		return errors.New("Password must not be your email address")
	}
	return nil
}

func registrationMessage(active bool) string {
	if active {
		return "Check your inbox to verify your email and choose your password."
	}
	return "Check your inbox to verify your email and choose your password. An administrator must approve the account before sign-in."
}

func authError(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": message})
}

func randomBase32Secret(length int) (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	out := make([]byte, length)
	if _, err := rand.Read(out); err != nil {
		return "", err
	}
	for i := range out {
		out[i] = alphabet[int(out[i])%len(alphabet)]
	}
	return string(out), nil
}

func randomToken(bytes int) (string, error) {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func challengeKey(token string) string {
	return "mfa_challenge:" + hashToken(token)
}

func mfaEnrollmentKey(userID uint) string {
	return fmt.Sprintf("mfa_enrollment:%d", userID)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func setJSON(key string, value any, ttl time.Duration) error {
	if repository.GetClient() == nil {
		return fmt.Errorf("session store unavailable")
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return repository.SetCache(key, string(encoded), ttl)
}

func getJSON(key string, out any) (bool, error) {
	if repository.GetClient() == nil {
		return false, fmt.Errorf("session store unavailable")
	}
	raw, err := repository.GetCache(key)
	if err != nil {
		return false, err
	}
	if raw == "" {
		return false, nil
	}
	return true, json.Unmarshal([]byte(raw), out)
}

func deleteKey(key string) error {
	if repository.GetClient() == nil {
		return nil
	}
	return repository.DeleteCache(key)
}
