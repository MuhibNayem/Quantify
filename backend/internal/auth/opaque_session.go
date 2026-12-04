package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"inventory/backend/internal/repository"
)

const (
	OpaqueSessionCookie       = "quantify_session"
	SecureOpaqueSessionCookie = "__Host-quantify_session"
)

type OpaqueSession struct {
	UserID                uint      `json:"userId"`
	Role                  string    `json:"role"`
	KeycloakSub           string    `json:"keycloakSub,omitempty"`
	EncryptedRefreshToken string    `json:"encryptedRefreshToken,omitempty"`
	MFASetupRequired      bool      `json:"mfaSetupRequired,omitempty"`
	CreatedAt             time.Time `json:"createdAt"`
	LastSeenAt            time.Time `json:"lastSeenAt"`
}

func sessionRedisKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "opaque_session:" + hex.EncodeToString(sum[:])
}

func sessionUserIndexKey(userID uint) string {
	return fmt.Sprintf("opaque_sessions:user:%d", userID)
}

func indexOpaqueSession(userID uint, key string, ttl time.Duration) error {
	client := repository.GetClient()
	if client == nil {
		return fmt.Errorf("session store unavailable")
	}
	ctx := context.Background()
	indexKey := sessionUserIndexKey(userID)
	if err := client.SAdd(ctx, indexKey, key).Err(); err != nil {
		return err
	}
	return client.Expire(ctx, indexKey, ttl).Err()
}

func unindexOpaqueSession(userID uint, key string) {
	client := repository.GetClient()
	if client == nil {
		return
	}
	_ = client.SRem(context.Background(), sessionUserIndexKey(userID), key).Err()
}

func newSessionID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func CreateOpaqueSession(data OpaqueSession, ttl time.Duration, secret string) (string, error) {
	if repository.GetClient() == nil {
		return "", fmt.Errorf("session store unavailable")
	}
	id, err := newSessionID()
	if err != nil {
		return "", err
	}
	if data.CreatedAt.IsZero() {
		data.CreatedAt = time.Now()
	}
	data.LastSeenAt = time.Now()
	if err := writeOpaqueSession(id, data, ttl, secret); err != nil {
		return "", err
	}
	if err := indexOpaqueSession(data.UserID, sessionRedisKey(id), ttl); err != nil {
		_ = DeleteOpaqueSession(id, secret)
		return "", err
	}
	return id, nil
}

func writeOpaqueSession(id string, data OpaqueSession, ttl time.Duration, secret string) error {
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	encrypted, err := EncryptSecret(secret, string(encoded))
	if err != nil {
		return err
	}
	return repository.SetCache(sessionRedisKey(id), "v1:"+encrypted, ttl)
}

func GetOpaqueSession(id, secret string) (*OpaqueSession, error) {
	if id == "" || repository.GetClient() == nil {
		return nil, nil
	}
	raw, err := repository.GetCache(sessionRedisKey(id))
	if err != nil {
		return nil, err
	}
	if raw == "" || !strings.HasPrefix(raw, "v1:") {
		return nil, nil
	}
	decrypted, err := DecryptSecret(secret, strings.TrimPrefix(raw, "v1:"))
	if err != nil {
		return nil, err
	}
	var data OpaqueSession
	if err := json.Unmarshal([]byte(decrypted), &data); err != nil {
		return nil, err
	}
	return &data, nil
}

func DeleteOpaqueSession(id, secret string) error {
	if id == "" || repository.GetClient() == nil {
		return nil
	}
	key := sessionRedisKey(id)
	if session, err := GetOpaqueSession(id, secret); err == nil && session != nil {
		unindexOpaqueSession(session.UserID, key)
	}
	return repository.DeleteCache(key)
}

func RotateOpaqueSession(oldID string, data OpaqueSession, ttl time.Duration, secret string) (string, error) {
	id, err := CreateOpaqueSession(data, ttl, secret)
	if err != nil {
		return "", err
	}
	if oldID != "" {
		_ = DeleteOpaqueSession(oldID, secret)
	}
	return id, nil
}

func ExtendOpaqueSession(id string, data OpaqueSession, ttl time.Duration, secret string) error {
	if id == "" {
		return fmt.Errorf("missing session")
	}
	data.LastSeenAt = time.Now()
	return writeOpaqueSession(id, data, ttl, secret)
}

func SetOpaqueSessionCookies(c *gin.Context, sessionID, csrf string, ttl time.Duration, secure bool) {
	c.SetSameSite(http.SameSiteLaxMode)
	name := OpaqueSessionCookie
	if secure {
		name = SecureOpaqueSessionCookie
	}
	c.SetCookie(name, sessionID, int(ttl.Seconds()), "/", "", secure, true)
	SetCSRFCookie(c, csrf, secure)
}

func OpaqueSessionIDFromRequest(c *gin.Context) string {
	if cookie, err := c.Cookie(SecureOpaqueSessionCookie); err == nil {
		return cookie
	}
	if cookie, err := c.Cookie(OpaqueSessionCookie); err == nil {
		return cookie
	}
	return ""
}

func DeleteOpaqueSessionsForUser(userID uint, secret string) error {
	client := repository.GetClient()
	if client == nil || userID == 0 {
		return nil
	}
	ctx := context.Background()
	indexKey := sessionUserIndexKey(userID)
	indexed, err := client.SMembers(ctx, indexKey).Result()
	if err == nil {
		for _, key := range indexed {
			_ = client.Del(ctx, key).Err()
		}
		_ = client.Del(ctx, indexKey).Err()
	}
	iter := client.Scan(ctx, 0, "opaque_session:*", 200).Iterator()
	var keys []string
	for iter.Next(ctx) {
		key := iter.Val()
		raw, err := client.Get(ctx, key).Result()
		if err != nil || !strings.HasPrefix(raw, "v1:") {
			continue
		}
		decrypted, err := DecryptSecret(secret, strings.TrimPrefix(raw, "v1:"))
		if err != nil {
			continue
		}
		var data OpaqueSession
		if json.Unmarshal([]byte(decrypted), &data) != nil {
			continue
		}
		if data.UserID == userID {
			keys = append(keys, key)
		}
	}
	if err := iter.Err(); err != nil {
		return err
	}
	if len(keys) == 0 {
		return nil
	}
	return client.Del(ctx, keys...).Err()
}

func EncryptSecret(secret, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	gcm, err := secretGCM(secret)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

func DecryptSecret(secret, encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	gcm, err := secretGCM(secret)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("encrypted secret is truncated")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

func secretGCM(secret string) (cipher.AEAD, error) {
	key := sha256.Sum256([]byte(strings.TrimSpace(secret)))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
