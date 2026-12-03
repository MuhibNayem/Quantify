package keycloak

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	BaseURL                 string
	Realm                   string
	BackendClientID         string
	BackendClientSecret     string
	ProvisionerClientID     string
	ProvisionerClientSecret string
	Timeout                 time.Duration
}

type Client struct {
	cfg  Config
	http *http.Client

	adminMu     sync.Mutex
	adminToken  string
	adminExpiry time.Time
}

type TokenResponse struct {
	AccessToken      string `json:"access_token"`
	ExpiresIn        int    `json:"expires_in"`
	RefreshExpiresIn int    `json:"refresh_expires_in"`
	RefreshToken     string `json:"refresh_token"`
	TokenType        string `json:"token_type"`
	IDToken          string `json:"id_token"`
	Scope            string `json:"scope"`
}

type APIError struct {
	StatusCode  int
	Code        string
	Description string
}

func (e *APIError) Error() string {
	if e.Description != "" {
		return fmt.Sprintf("keycloak: %s (%s)", e.Description, e.Code)
	}
	if e.Code != "" {
		return fmt.Sprintf("keycloak: %s", e.Code)
	}
	return fmt.Sprintf("keycloak: status %d", e.StatusCode)
}

type UserRepresentation struct {
	ID               string              `json:"id,omitempty"`
	Username         string              `json:"username,omitempty"`
	Email            string              `json:"email,omitempty"`
	FirstName        string              `json:"firstName,omitempty"`
	LastName         string              `json:"lastName,omitempty"`
	Enabled          bool                `json:"enabled"`
	EmailVerified    bool                `json:"emailVerified"`
	Attributes       map[string][]string `json:"attributes,omitempty"`
	RequiredActions  []string            `json:"requiredActions,omitempty"`
	Credentials      []Credential        `json:"credentials,omitempty"`
	CreatedTimestamp int64               `json:"createdTimestamp,omitempty"`
}

type Credential struct {
	ID             string `json:"id,omitempty"`
	Type           string `json:"type"`
	UserLabel      string `json:"userLabel,omitempty"`
	Value          string `json:"value,omitempty"`
	SecretData     string `json:"secretData,omitempty"`
	CredentialData string `json:"credentialData,omitempty"`
	Temporary      bool   `json:"temporary,omitempty"`
	CreatedDate    int64  `json:"createdDate,omitempty"`
}

type RoleRepresentation struct {
	ID          string              `json:"id,omitempty"`
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	Composite   bool                `json:"composite,omitempty"`
	ClientRole  bool                `json:"clientRole,omitempty"`
	ContainerID string              `json:"containerId,omitempty"`
	Attributes  map[string][]string `json:"attributes,omitempty"`
}

type Claims struct {
	Subject           string `json:"sub"`
	PreferredUsername string `json:"preferred_username"`
	Email             string `json:"email"`
	GivenName         string `json:"given_name"`
	FamilyName        string `json:"family_name"`
	Name              string `json:"name"`
	RealmAccess       struct {
		Roles []string `json:"roles"`
	} `json:"realm_access"`
}

func NewClient(cfg Config) *Client {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

func (c *Client) Configured() bool {
	return c != nil && c.cfg.BaseURL != "" && c.cfg.Realm != ""
}

func (c *Client) BackendClientID() string {
	if c == nil {
		return ""
	}
	return c.cfg.BackendClientID
}

func (c *Client) CanProvision() bool {
	return c.canProvision()
}

func (c *Client) canProvision() bool {
	return c.Configured() && c.cfg.ProvisionerClientID != "" && c.cfg.ProvisionerClientSecret != ""
}

func (c *Client) tokenURL() string {
	return fmt.Sprintf("%s/realms/%s/protocol/openid-connect/token", c.cfg.BaseURL, url.PathEscape(c.cfg.Realm))
}

func (c *Client) logoutURL() string {
	return fmt.Sprintf("%s/realms/%s/protocol/openid-connect/logout", c.cfg.BaseURL, url.PathEscape(c.cfg.Realm))
}

func (c *Client) adminURL(path string) string {
	return fmt.Sprintf("%s/admin/realms/%s%s", c.cfg.BaseURL, url.PathEscape(c.cfg.Realm), path)
}

func (c *Client) Login(ctx context.Context, identifier, password, otp string) (*TokenResponse, error) {
	if !c.Configured() || c.cfg.BackendClientSecret == "" {
		return nil, &APIError{StatusCode: http.StatusServiceUnavailable, Code: "identity_not_configured", Description: "identity provider is not configured"}
	}
	form := url.Values{
		"grant_type":    {"password"},
		"client_id":     {c.cfg.BackendClientID},
		"client_secret": {c.cfg.BackendClientSecret},
		"username":      {identifier},
		"password":      {password},
		"scope":         {"openid"},
	}
	if otp != "" {
		form.Set("totp", otp)
	}
	return c.tokenRequest(ctx, form)
}

func (c *Client) Refresh(ctx context.Context, refreshToken string) (*TokenResponse, error) {
	if !c.Configured() || c.cfg.BackendClientSecret == "" {
		return nil, &APIError{StatusCode: http.StatusServiceUnavailable, Code: "identity_not_configured", Description: "identity provider is not configured"}
	}
	return c.tokenRequest(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {c.cfg.BackendClientID},
		"client_secret": {c.cfg.BackendClientSecret},
		"refresh_token": {refreshToken},
	})
}

func (c *Client) UserInfo(ctx context.Context, accessToken string) (*Claims, error) {
	if !c.Configured() || accessToken == "" {
		return nil, &APIError{StatusCode: http.StatusServiceUnavailable, Code: "identity_not_configured", Description: "identity provider is not configured"}
	}
	endpoint := fmt.Sprintf("%s/realms/%s/protocol/openid-connect/userinfo", c.cfg.BaseURL, url.PathEscape(c.cfg.Realm))
	var claims Claims
	err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &claims, func(req *http.Request) {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	})
	if err != nil {
		return nil, err
	}
	if claims.Subject == "" {
		return nil, &APIError{StatusCode: http.StatusBadGateway, Code: "missing_subject", Description: "identity provider did not return a subject"}
	}
	return &claims, nil
}

func (c *Client) Logout(ctx context.Context, refreshToken string) error {
	if !c.Configured() || refreshToken == "" {
		return nil
	}
	form := url.Values{
		"client_id":     {c.cfg.BackendClientID},
		"client_secret": {c.cfg.BackendClientSecret},
		"refresh_token": {refreshToken},
	}
	return c.doForm(ctx, c.logoutURL(), form, nil)
}

func (c *Client) tokenRequest(ctx context.Context, form url.Values) (*TokenResponse, error) {
	var token TokenResponse
	if err := c.doForm(ctx, c.tokenURL(), form, &token); err != nil {
		return nil, err
	}
	if token.AccessToken == "" {
		return nil, &APIError{StatusCode: http.StatusBadGateway, Code: "empty_token", Description: "identity provider returned no access token"}
	}
	return &token, nil
}

func (c *Client) AdminToken(ctx context.Context) (string, error) {
	if !c.canProvision() {
		return "", &APIError{StatusCode: http.StatusServiceUnavailable, Code: "provisioner_not_configured", Description: "identity provisioner is not configured"}
	}

	c.adminMu.Lock()
	defer c.adminMu.Unlock()
	if c.adminToken != "" && time.Now().Before(c.adminExpiry) {
		return c.adminToken, nil
	}

	var token TokenResponse
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {c.cfg.ProvisionerClientID},
		"client_secret": {c.cfg.ProvisionerClientSecret},
	}
	if err := c.doForm(ctx, c.tokenURL(), form, &token); err != nil {
		return "", err
	}
	if token.AccessToken == "" {
		return "", &APIError{StatusCode: http.StatusBadGateway, Code: "empty_admin_token", Description: "identity provider returned no admin token"}
	}

	lifetime := time.Duration(token.ExpiresIn) * time.Second
	if lifetime <= 0 {
		lifetime = 60 * time.Second
	}
	c.adminToken = token.AccessToken
	c.adminExpiry = time.Now().Add(lifetime - 30*time.Second)
	return c.adminToken, nil
}

func (c *Client) FindUserByEmail(ctx context.Context, email string) (*UserRepresentation, error) {
	if strings.TrimSpace(email) == "" {
		return nil, nil
	}
	q := url.Values{}
	q.Set("email", email)
	q.Set("exact", "true")
	q.Set("briefRepresentation", "false")
	q.Set("max", "2")
	var users []UserRepresentation
	if err := c.adminJSON(ctx, http.MethodGet, c.adminURL("/users")+"?"+q.Encode(), nil, &users); err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, nil
	}
	return &users[0], nil
}

func (c *Client) FindUserByUsername(ctx context.Context, username string) (*UserRepresentation, error) {
	if strings.TrimSpace(username) == "" {
		return nil, nil
	}
	q := url.Values{}
	q.Set("username", username)
	q.Set("exact", "true")
	q.Set("briefRepresentation", "false")
	q.Set("max", "2")
	var users []UserRepresentation
	if err := c.adminJSON(ctx, http.MethodGet, c.adminURL("/users")+"?"+q.Encode(), nil, &users); err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, nil
	}
	return &users[0], nil
}

func (c *Client) GetUser(ctx context.Context, id string) (*UserRepresentation, error) {
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	var user UserRepresentation
	if err := c.adminJSON(ctx, http.MethodGet, c.adminURL("/users/"+url.PathEscape(id)), nil, &user); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &user, nil
}

func (c *Client) CreateUser(ctx context.Context, user UserRepresentation) (*UserRepresentation, error) {
	headers := http.Header{}
	err := c.adminJSONWithHeaders(ctx, http.MethodPost, c.adminURL("/users"), user, nil, headers)
	if err != nil {
		return nil, err
	}

	if location := headers.Get("Location"); location != "" {
		parts := strings.Split(strings.TrimRight(location, "/"), "/")
		if id := parts[len(parts)-1]; id != "" {
			user.ID = id
			return &user, nil
		}
	}
	created, err := c.FindUserByUsername(ctx, user.Username)
	if err != nil {
		return nil, err
	}
	if created == nil {
		return nil, &APIError{StatusCode: http.StatusBadGateway, Code: "user_not_created", Description: "identity provider did not return the created user"}
	}
	return created, nil
}

func (c *Client) UpdateUser(ctx context.Context, id string, user UserRepresentation) error {
	return c.adminJSON(ctx, http.MethodPut, c.adminURL("/users/"+url.PathEscape(id)), user, nil)
}

// SendVerifyEmail asks Keycloak to email the verify-email action link. The
// redirect must be registered on the client; Keycloak performs the required
// actions (including UPDATE_PASSWORD when present) before redirecting back.
func (c *Client) SendVerifyEmail(ctx context.Context, userID, clientID, redirectURI string, lifespanSeconds int) error {
	q := url.Values{}
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	if lifespanSeconds > 0 {
		q.Set("lifespan", strconv.Itoa(lifespanSeconds))
	}
	return c.adminJSON(ctx, http.MethodPut,
		c.adminURL("/users/"+url.PathEscape(userID)+"/send-verify-email")+"?"+q.Encode(), nil, nil)
}

// SendActionsEmail asks Keycloak to mint and email a single-use action link.
func (c *Client) SendActionsEmail(ctx context.Context, userID string, actions []string, clientID, redirectURI string, lifespanSeconds int) error {
	q := url.Values{}
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	if lifespanSeconds > 0 {
		q.Set("lifespan", strconv.Itoa(lifespanSeconds))
	}
	return c.adminJSON(ctx, http.MethodPut,
		c.adminURL("/users/"+url.PathEscape(userID)+"/execute-actions-email")+"?"+q.Encode(), actions, nil)
}

func (c *Client) GetCredentials(ctx context.Context, userID string) ([]Credential, error) {
	var credentials []Credential
	if err := c.adminJSON(ctx, http.MethodGet,
		c.adminURL("/users/"+url.PathEscape(userID)+"/credentials"), nil, &credentials); err != nil {
		return nil, err
	}
	return credentials, nil
}

func (c *Client) HasOTP(ctx context.Context, userID string) (bool, error) {
	credentials, err := c.GetCredentials(ctx, userID)
	if err != nil {
		return false, err
	}
	for _, credential := range credentials {
		if credential.Type == "otp" {
			return true, nil
		}
	}
	return false, nil
}

// AddOTP writes an authenticator-app credential in Keycloak's own storage
// format. The caller must verify one code before calling this.
func (c *Client) AddOTP(ctx context.Context, userID, secret, label string) error {
	credential := Credential{
		Type:           "otp",
		UserLabel:      label,
		SecretData:     `{"value":` + strconv.Quote(secret) + `}`,
		CredentialData: `{"subType":"totp","digits":6,"counter":0,"period":30,"algorithm":"HmacSHA1"}`,
	}
	// Do not use UpdateUser here: UserRepresentation carries enabled/emailVerified
	// booleans and a credential-only update must not change account state.
	return c.adminJSON(ctx, http.MethodPut, c.adminURL("/users/"+url.PathEscape(userID)), map[string]any{
		"credentials": []Credential{credential},
	}, nil)
}

func (c *Client) RemoveCredential(ctx context.Context, userID, credentialID string) error {
	err := c.adminJSON(ctx, http.MethodDelete,
		c.adminURL("/users/"+url.PathEscape(userID)+"/credentials/"+url.PathEscape(credentialID)), nil, nil)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return nil
	}
	return err
}

func (c *Client) SetPassword(ctx context.Context, id, password string, temporary bool) error {
	credential := Credential{Type: "password", Value: password, Temporary: temporary}
	return c.adminJSON(ctx, http.MethodPut, c.adminURL("/users/"+url.PathEscape(id)+"/reset-password"), credential, nil)
}

func (c *Client) DeleteUser(ctx context.Context, id string) error {
	err := c.adminJSON(ctx, http.MethodDelete, c.adminURL("/users/"+url.PathEscape(id)), nil, nil)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return nil
	}
	return err
}

func (c *Client) GetUserRealmRoles(ctx context.Context, userID string) ([]string, error) {
	var roles []RoleRepresentation
	if err := c.adminJSON(ctx, http.MethodGet, c.adminURL("/users/"+url.PathEscape(userID)+"/role-mappings/realm"), nil, &roles); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(roles))
	for _, role := range roles {
		names = append(names, role.Name)
	}
	return names, nil
}

func (c *Client) AssignRealmRole(ctx context.Context, userID, roleName string) error {
	role, err := c.GetRealmRole(ctx, roleName)
	if err != nil {
		return err
	}
	if role == nil {
		return &APIError{StatusCode: http.StatusNotFound, Code: "role_not_found", Description: "realm role " + roleName + " does not exist"}
	}
	err = c.adminJSON(ctx, http.MethodPost, c.adminURL("/users/"+url.PathEscape(userID)+"/role-mappings/realm"), []RoleRepresentation{*role}, nil)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
		return nil
	}
	return err
}

// RemoveRealmRole removes a direct realm-role mapping from a user. Composite
// permission roles are not separate user mappings, so callers only pass app
// role names here.
func (c *Client) RemoveRealmRole(ctx context.Context, userID, roleName string) error {
	role, err := c.GetRealmRole(ctx, roleName)
	if err != nil {
		return err
	}
	if role == nil {
		return nil
	}
	err = c.adminJSON(ctx, http.MethodDelete, c.adminURL("/users/"+url.PathEscape(userID)+"/role-mappings/realm"), []RoleRepresentation{*role}, nil)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return nil
	}
	return err
}

func (c *Client) ListRealmRoles(ctx context.Context) ([]RoleRepresentation, error) {
	const pageSize = 100
	roles := make([]RoleRepresentation, 0)
	for first := 0; ; first += pageSize {
		q := url.Values{}
		q.Set("first", strconv.Itoa(first))
		q.Set("max", strconv.Itoa(pageSize))
		q.Set("briefRepresentation", "false")
		var page []RoleRepresentation
		if err := c.adminJSON(ctx, http.MethodGet, c.adminURL("/roles")+"?"+q.Encode(), nil, &page); err != nil {
			return nil, err
		}
		roles = append(roles, page...)
		if len(page) < pageSize {
			return roles, nil
		}
	}
}

func (c *Client) GetRealmRole(ctx context.Context, roleName string) (*RoleRepresentation, error) {
	if strings.TrimSpace(roleName) == "" {
		return nil, nil
	}
	var role RoleRepresentation
	if err := c.adminJSON(ctx, http.MethodGet, c.adminURL("/roles/"+url.PathEscape(roleName)), nil, &role); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &role, nil
}

func (c *Client) CreateRealmRole(ctx context.Context, role RoleRepresentation) error {
	return c.adminJSON(ctx, http.MethodPost, c.adminURL("/roles"), role, nil)
}

func (c *Client) UpdateRealmRole(ctx context.Context, roleName string, role RoleRepresentation) error {
	return c.adminJSON(ctx, http.MethodPut, c.adminURL("/roles/"+url.PathEscape(roleName)), role, nil)
}

func (c *Client) DeleteRealmRole(ctx context.Context, roleName string) error {
	err := c.adminJSON(ctx, http.MethodDelete, c.adminURL("/roles/"+url.PathEscape(roleName)), nil, nil)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return nil
	}
	return err
}

func (c *Client) GetRoleComposites(ctx context.Context, roleName string) ([]RoleRepresentation, error) {
	var roles []RoleRepresentation
	if err := c.adminJSON(ctx, http.MethodGet, c.adminURL("/roles/"+url.PathEscape(roleName)+"/composites"), nil, &roles); err != nil {
		return nil, err
	}
	return roles, nil
}

func (c *Client) AddRoleComposites(ctx context.Context, roleName string, roles []RoleRepresentation) error {
	if len(roles) == 0 {
		return nil
	}
	return c.adminJSON(ctx, http.MethodPost, c.adminURL("/roles/"+url.PathEscape(roleName)+"/composites"), roles, nil)
}

func (c *Client) RemoveRoleComposites(ctx context.Context, roleName string, roles []RoleRepresentation) error {
	if len(roles) == 0 {
		return nil
	}
	return c.adminJSON(ctx, http.MethodDelete, c.adminURL("/roles/"+url.PathEscape(roleName)+"/composites"), roles, nil)
}

func (c *Client) adminJSON(ctx context.Context, method, endpoint string, body any, out any) error {
	return c.adminJSONWithHeaders(ctx, method, endpoint, body, out, nil)
}

func (c *Client) adminJSONWithHeaders(ctx context.Context, method, endpoint string, body any, out any, headers http.Header) error {
	token, err := c.AdminToken(ctx)
	if err != nil {
		return err
	}
	return c.doJSONWithResponseHeaders(ctx, method, endpoint, body, out, headers, func(req *http.Request) {
		req.Header.Set("Authorization", "Bearer "+token)
	})
}

func (c *Client) doForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	return c.doRequest(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()), out, nil, func(req *http.Request) {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
}

func (c *Client) doJSON(ctx context.Context, method, endpoint string, body any, out any, decorate func(*http.Request)) error {
	return c.doJSONWithResponseHeaders(ctx, method, endpoint, body, out, nil, decorate)
}

func (c *Client) doJSONWithResponseHeaders(ctx context.Context, method, endpoint string, body any, out any, responseHeaders http.Header, decorate func(*http.Request)) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = strings.NewReader(string(encoded))
	}
	return c.doRequest(ctx, method, endpoint, reader, out, responseHeaders, func(req *http.Request) {
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if decorate != nil {
			decorate(req)
		}
	})
}

func (c *Client) doRequest(ctx context.Context, method, endpoint string, body io.Reader, out any, responseHeaders http.Header, decorate func(*http.Request)) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if decorate != nil {
		decorate(req)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return &APIError{StatusCode: http.StatusBadGateway, Code: "identity_unreachable", Description: err.Error()}
	}
	defer resp.Body.Close()
	if responseHeaders != nil {
		for key, values := range resp.Header {
			responseHeaders[key] = values
		}
	}

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := &APIError{StatusCode: resp.StatusCode}
		var kcErr struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
			ErrorMessage     string `json:"errorMessage"`
		}
		if json.Unmarshal(payload, &kcErr) == nil {
			apiErr.Code = kcErr.Error
			apiErr.Description = kcErr.ErrorDescription
			if apiErr.Description == "" {
				apiErr.Description = kcErr.ErrorMessage
			}
		}
		if apiErr.Description == "" {
			apiErr.Description = strings.TrimSpace(string(payload))
		}
		return apiErr
	}

	if out != nil && len(payload) > 0 {
		if err := json.Unmarshal(payload, out); err != nil {
			return fmt.Errorf("keycloak: decode response: %w", err)
		}
	}
	return nil
}

func ClaimsFromAccessToken(accessToken string) (*Claims, error) {
	parts := strings.Split(accessToken, ".")
	if len(parts) < 2 {
		return nil, fmt.Errorf("keycloak: malformed access token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("keycloak: decode access token: %w", err)
	}
	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("keycloak: parse access token: %w", err)
	}
	return &claims, nil
}
