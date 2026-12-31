package auth_test

import (
	"bytes"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/friendsofshopware/shopmon/api/internal/testutil"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mldsaAuthenticator is a minimal software authenticator that creates ML-DSA-65
// passkeys (RFC 9964), which descope/virtualwebauthn cannot produce.
type mldsaAuthenticator struct {
	key          *mldsa.PrivateKey
	credentialID []byte
	counter      uint32
}

func newMLDSAAuthenticator(t *testing.T) *mldsaAuthenticator {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	require.NoError(t, err)
	credentialID := make([]byte, 32)
	_, err = rand.Read(credentialID)
	require.NoError(t, err)
	return &mldsaAuthenticator{key: key, credentialID: credentialID}
}

func (a *mldsaAuthenticator) clientData(t *testing.T, ceremony, challenge string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"type": ceremony, "challenge": challenge, "origin": passkeyTestRP.Origin, "crossOrigin": false,
	})
	require.NoError(t, err)
	return data
}

func (a *mldsaAuthenticator) authData(flags byte, attested []byte) []byte {
	rpIDHash := sha256.Sum256([]byte(passkeyTestRP.ID))
	data := append([]byte{}, rpIDHash[:]...)
	data = append(data, flags)
	data = binary.BigEndian.AppendUint32(data, a.counter)
	return append(data, attested...)
}

func (a *mldsaAuthenticator) attestation(t *testing.T, challenge string) map[string]any {
	t.Helper()
	coseKey, err := webauthncbor.Marshal(struct {
		KeyType   int64  `cbor:"1,keyasint"`
		Algorithm int64  `cbor:"3,keyasint"`
		PublicKey []byte `cbor:"-1,keyasint"`
	}{int64(webauthncose.AKP), int64(webauthncose.AlgMLDSA65), a.key.PublicKey().Bytes()})
	require.NoError(t, err)

	attested := make([]byte, 16) // AAGUID
	attested = binary.BigEndian.AppendUint16(attested, uint16(len(a.credentialID)))
	attested = append(attested, a.credentialID...)
	attested = append(attested, coseKey...)

	// UP | UV | AT
	attestationObject, err := webauthncbor.Marshal(struct {
		Format    string         `cbor:"fmt"`
		Statement map[string]any `cbor:"attStmt"`
		AuthData  []byte         `cbor:"authData"`
	}{"none", map[string]any{}, a.authData(0x45, attested)})
	require.NoError(t, err)

	encode := base64.RawURLEncoding.EncodeToString
	return map[string]any{
		"id": encode(a.credentialID), "rawId": encode(a.credentialID), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    encode(a.clientData(t, "webauthn.create", challenge)),
			"attestationObject": encode(attestationObject),
			"transports":        []string{"internal"},
		},
	}
}

func (a *mldsaAuthenticator) assertion(t *testing.T, challenge string, userHandle []byte) map[string]any {
	t.Helper()
	a.counter++
	clientData := a.clientData(t, "webauthn.get", challenge)
	authData := a.authData(0x05, nil) // UP | UV
	clientDataHash := sha256.Sum256(clientData)
	signature, err := a.key.Sign(rand.Reader, append(append([]byte{}, authData...), clientDataHash[:]...), &mldsa.Options{})
	require.NoError(t, err)

	encode := base64.RawURLEncoding.EncodeToString
	return map[string]any{
		"id": encode(a.credentialID), "rawId": encode(a.credentialID), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    encode(clientData),
			"authenticatorData": encode(authData),
			"signature":         encode(signature),
			"userHandle":        encode(userHandle),
		},
	}
}

func passkeyChallenge(t *testing.T, resp *http.Response) (challengeKey, challenge string) {
	t.Helper()
	defer func() { _ = resp.Body.Close() }()
	var options struct {
		Options struct {
			PublicKey struct {
				Challenge string `json:"challenge"`
			} `json:"publicKey"`
		} `json:"options"`
		ChallengeKey string `json:"challengeKey"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&options))
	return options.ChallengeKey, options.Options.PublicKey.Challenge
}

func TestPasskeyMLDSARegistrationAndLogin(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Passkey User", "passkey@example.com", "user")
	authenticator := newMLDSAAuthenticator(t)

	req := testutil.NewRequest(t, "POST", env.Server.URL+"/api/auth/passkey/register-options", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	challengeKey, challenge := passkeyChallenge(t, resp)

	body := authenticator.attestation(t, challenge)
	body["challengeKey"] = challengeKey
	encoded, _ := json.Marshal(body)
	req = testutil.NewRequest(t, "POST", env.Server.URL+"/api/auth/passkey/register", bytes.NewReader(encoded))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		require.Equal(t, http.StatusOK, resp.StatusCode, "register failed: body=%s", string(raw))
	}
	_ = resp.Body.Close()

	var storedKeyLength int
	require.NoError(t, env.Pool.QueryRow(t.Context(),
		`SELECT length(public_key) FROM passkey WHERE user_id = 'user-1'`).Scan(&storedKeyLength))
	assert.Greater(t, storedKeyLength, 1952, "the stored key must hold the full ML-DSA-65 public key")

	resp, err = testutil.Post(t, env.Server.URL+"/api/auth/passkey/login-options", "application/json", nil)
	require.NoError(t, err)
	challengeKey, challenge = passkeyChallenge(t, resp)

	body = authenticator.assertion(t, challenge, []byte("user-1"))
	body["challengeKey"] = challengeKey
	encoded, _ = json.Marshal(body)
	resp, err = testutil.Post(t, env.Server.URL+"/api/auth/passkey/login", "application/json", bytes.NewReader(encoded))
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		require.Equal(t, http.StatusOK, resp.StatusCode, "login failed: body=%s", string(raw))
	}

	var result struct {
		Token string `json:"token"`
		User  struct {
			Email string `json:"email"`
		} `json:"user"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&result))
	assert.NotEmpty(t, result.Token)
	assert.Equal(t, "passkey@example.com", result.User.Email)
}
