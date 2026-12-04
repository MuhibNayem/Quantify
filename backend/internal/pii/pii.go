package pii

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
)

const prefix = "v1:"

var (
	mu       sync.RWMutex
	aead     cipher.AEAD
	nonceKey []byte
)

// Init derives the AES-256-GCM key from PII_ENCRYPTION_KEY. Base64 and hex
// values are decoded; any other non-empty value is hashed with SHA-256 so the
// deployment can use the existing SESSION_SECRET as a migration fallback.
func Init(secret string) error {
	secret = strings.TrimSpace(secret)
	mu.Lock()
	defer mu.Unlock()
	if secret == "" {
		aead = nil
		nonceKey = nil
		return nil
	}
	key := deriveKey(secret)
	block, err := aes.NewCipher(key)
	if err != nil {
		return fmt.Errorf("initialize PII cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return fmt.Errorf("initialize PII GCM: %w", err)
	}
	aead = gcm
	nonceKey = deriveSubkey(key, "nonce")
	return nil
}

func deriveKey(secret string) []byte {
	if decoded, err := base64.StdEncoding.DecodeString(secret); err == nil && len(decoded) == 32 {
		return decoded
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(secret); err == nil && len(decoded) == 32 {
		return decoded
	}
	if decoded, err := hex.DecodeString(secret); err == nil && len(decoded) == 32 {
		return decoded
	}
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

func deriveSubkey(key []byte, label string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("quantify-pii:" + label))
	return mac.Sum(nil)
}

func Enabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return aead != nil
}

func IsEncrypted(value string) bool {
	return strings.HasPrefix(value, prefix)
}

// Encrypt uses a random nonce. It is suitable for names and addresses where
// equality searches are not required.
func Encrypt(value string) (string, error) {
	if value == "" || IsEncrypted(value) {
		return value, nil
	}
	mu.RLock()
	gcm := aead
	mu.RUnlock()
	if gcm == nil {
		return value, nil
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generate PII nonce: %w", err)
	}
	return seal(gcm, nonce, value), nil
}

// EncryptDeterministic uses a value-derived nonce so equality lookups and
// unique indexes on email/phone continue to work. This exposes equality
// frequency, so it is used only for high-cardinality identifiers.
func EncryptDeterministic(value string) (string, error) {
	if value == "" || IsEncrypted(value) {
		return value, nil
	}
	mu.RLock()
	gcm := aead
	key := nonceKey
	mu.RUnlock()
	if gcm == nil {
		return value, nil
	}
	normalized := strings.ToLower(strings.TrimSpace(value))
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(normalized))
	sum := mac.Sum(nil)
	nonce := make([]byte, gcm.NonceSize())
	copy(nonce, sum)
	return seal(gcm, nonce, normalized), nil
}

func seal(gcm cipher.AEAD, nonce []byte, value string) string {
	sealed := gcm.Seal(nil, nonce, []byte(value), []byte("quantify-pii"))
	raw := append(append([]byte(nil), nonce...), sealed...)
	return prefix + base64.RawURLEncoding.EncodeToString(raw)
}

// Decrypt returns plaintext for encrypted values and legacy plaintext
// unchanged. A corrupt encrypted value is an error rather than a silent
// plaintext fallback.
func Decrypt(value string) (string, error) {
	if !IsEncrypted(value) {
		return value, nil
	}
	mu.RLock()
	gcm := aead
	mu.RUnlock()
	if gcm == nil {
		return "", errors.New("PII encryption key is not configured")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(value, prefix))
	if err != nil {
		return "", fmt.Errorf("decode PII ciphertext: %w", err)
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("PII ciphertext is truncated")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte("quantify-pii"))
	if err != nil {
		return "", fmt.Errorf("decrypt PII ciphertext: %w", err)
	}
	return string(plaintext), nil
}
