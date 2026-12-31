package crypto

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testKey = "0123456789abcdef0123456789abcdef"

func TestEncryptDecryptRoundTrip(t *testing.T) {
	encrypted, err := Encrypt("slack://default?webhook_url=x", testKey)
	require.NoError(t, err)

	plaintext, err := Decrypt(encrypted, testKey)
	require.NoError(t, err)
	assert.Equal(t, "slack://default?webhook_url=x", plaintext)
}

func TestDecryptRejectsWrongIVLength(t *testing.T) {
	assert.NotPanics(t, func() {
		_, err := Decrypt("AA==:AA==", testKey)
		require.Error(t, err)
	})
}

func TestEncryptUsesV2Format(t *testing.T) {
	encrypted, err := Encrypt("secret", testKey)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(encrypted, "v2:"))
	assert.False(t, IsLegacy(encrypted))
}

func TestEncryptIsRandomized(t *testing.T) {
	a, err := Encrypt("secret", testKey)
	require.NoError(t, err)
	b, err := Encrypt("secret", testKey)
	require.NoError(t, err)
	assert.NotEqual(t, a, b)
}

func TestDecryptReadsLegacyValues(t *testing.T) {
	for _, key := range []string{"0123456789abcdef", "0123456789abcdef01234567", testKey} {
		legacy, err := encryptLegacy("client-secret", key)
		require.NoError(t, err)
		assert.True(t, IsLegacy(legacy))

		plaintext, err := Decrypt(legacy, key)
		require.NoError(t, err, "key length %d", len(key))
		assert.Equal(t, "client-secret", plaintext)
	}
}

func TestEncryptAcceptsAnySecretLengthFromMinimum(t *testing.T) {
	long := strings.Repeat("x", 64)
	encrypted, err := Encrypt("secret", long)
	require.NoError(t, err)
	plaintext, err := Decrypt(encrypted, long)
	require.NoError(t, err)
	assert.Equal(t, "secret", plaintext)

	_, err = Encrypt("secret", "too-short")
	require.Error(t, err)
}

func TestDecryptRejectsWrongSecretAndTampering(t *testing.T) {
	encrypted, err := Encrypt("secret", testKey)
	require.NoError(t, err)

	_, err = Decrypt(encrypted, "another-secret-of-32-bytes-long!")
	require.Error(t, err)

	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encrypted, "v2:"))
	require.NoError(t, err)
	raw[len(raw)-1] ^= 1
	_, err = Decrypt("v2:"+base64.StdEncoding.EncodeToString(raw), testKey)
	require.Error(t, err)

	assert.NotPanics(t, func() {
		_, err := Decrypt("v2:AA==", testKey)
		require.Error(t, err)
	})
}
