package pii

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	require.NoError(t, Init("unit-test-pii-key"))
	t.Cleanup(func() { _ = Init("") })

	encrypted, err := Encrypt("1 Main Street")
	require.NoError(t, err)
	assert.True(t, IsEncrypted(encrypted))
	assert.NotContains(t, encrypted, "Main")
	decrypted, err := Decrypt(encrypted)
	require.NoError(t, err)
	assert.Equal(t, "1 Main Street", decrypted)
}

func TestDeterministicEncryptionSupportsEqualityLookup(t *testing.T) {
	require.NoError(t, Init("unit-test-pii-key"))
	t.Cleanup(func() { _ = Init("") })

	first, err := EncryptDeterministic("Customer@Example.Test")
	require.NoError(t, err)
	second, err := EncryptDeterministic("customer@example.test")
	require.NoError(t, err)
	assert.Equal(t, first, second)
	decrypted, err := Decrypt(first)
	require.NoError(t, err)
	assert.Equal(t, "customer@example.test", decrypted)
}

func TestLegacyPlaintextPassesThrough(t *testing.T) {
	require.NoError(t, Init("unit-test-pii-key"))
	t.Cleanup(func() { _ = Init("") })

	value, err := Decrypt("legacy@example.test")
	require.NoError(t, err)
	assert.Equal(t, "legacy@example.test", value)
}

func TestWrongKeyFailsClosed(t *testing.T) {
	require.NoError(t, Init("first-key"))
	encrypted, err := Encrypt("sensitive")
	require.NoError(t, err)
	require.NoError(t, Init("second-key"))
	_, err = Decrypt(encrypted)
	assert.Error(t, err)
	_ = Init("")
}
