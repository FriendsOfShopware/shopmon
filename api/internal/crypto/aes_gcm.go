// Package crypto encrypts the secrets Shopmon stores in the database, such as
// shop API credentials and notification destination DSNs.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
)

// v2Prefix marks values sealed with AES-256-GCM under a key derived from
// APP_SECRET with HKDF-SHA256. Values without it use the legacy format.
const v2Prefix = "v2:"

// v2KeyInfo binds the derived key to this one use of APP_SECRET, so the same
// secret can safely derive other keys later.
const v2KeyInfo = "shopmon/database-secrets/v2"

// MinSecretLength is the shortest APP_SECRET that is accepted.
const MinSecretLength = 16

// Encrypt seals plaintext with AES-256-GCM. The key is derived from secret
// with HKDF-SHA256, so it is always 256 bits whatever the secret's length.
func Encrypt(plaintext string, secret string) (string, error) {
	aead, err := v2AEAD(secret)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return v2Prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a value from Encrypt, or one in the legacy format.
func Decrypt(encrypted string, secret string) (string, error) {
	if !IsLegacy(encrypted) {
		return decryptV2(encrypted, secret)
	}
	return decryptLegacy(encrypted, secret)
}

// IsLegacy reports whether encrypted still uses the legacy format, which used
// APP_SECRET directly as the AES key and should be re-encrypted.
func IsLegacy(encrypted string) bool {
	return !strings.HasPrefix(encrypted, v2Prefix)
}

func v2AEAD(secret string) (cipher.AEAD, error) {
	if len(secret) < MinSecretLength {
		return nil, fmt.Errorf("app secret must be at least %d bytes", MinSecretLength)
	}
	key, err := hkdf.Key(sha256.New, []byte(secret), nil, v2KeyInfo, 32)
	if err != nil {
		return nil, fmt.Errorf("derive key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return aead, nil
}

func decryptV2(encrypted string, secret string) (string, error) {
	sealed, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encrypted, v2Prefix))
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	aead, err := v2AEAD(secret)
	if err != nil {
		return "", err
	}
	if len(sealed) < aead.NonceSize()+aead.Overhead() {
		return "", fmt.Errorf("decode ciphertext: too short")
	}
	nonce, ciphertext := sealed[:aead.NonceSize()], sealed[aead.NonceSize():]
	plaintext, err := aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt: %w", err)
	}
	return string(plaintext), nil
}

// legacyAEAD uses the secret's bytes directly as the AES key, so its strength
// depends on the secret's length (16, 24 or 32 bytes), with a 16-byte nonce.
func legacyAEAD(secret string) (cipher.AEAD, error) {
	block, err := aes.NewCipher([]byte(secret))
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	aead, err := cipher.NewGCMWithNonceSize(block, 16)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return aead, nil
}

// encryptLegacy writes the legacy format. Only tests use it, to produce values
// that existing installations still hold.
func encryptLegacy(plaintext string, secret string) (string, error) {
	aead, err := legacyAEAD(secret)
	if err != nil {
		return "", err
	}
	iv := make([]byte, aead.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return "", fmt.Errorf("generate iv: %w", err)
	}
	ciphertext := aead.Seal(nil, iv, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(iv) + ":" + base64.StdEncoding.EncodeToString(ciphertext), nil
}

func decryptLegacy(encrypted string, secret string) (string, error) {
	parts := strings.SplitN(encrypted, ":", 2)
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid encrypted format")
	}
	iv, err := base64.StdEncoding.DecodeString(parts[0])
	if err != nil {
		return "", fmt.Errorf("decode iv: %w", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	aead, err := legacyAEAD(secret)
	if err != nil {
		return "", err
	}
	// Open panics on a nonce of the wrong size, which a corrupted stored value
	// could reach; report it as an ordinary decryption error instead.
	if len(iv) != aead.NonceSize() {
		return "", fmt.Errorf("decode iv: want %d bytes, got %d", aead.NonceSize(), len(iv))
	}
	plaintext, err := aead.Open(nil, iv, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt: %w", err)
	}
	return string(plaintext), nil
}
