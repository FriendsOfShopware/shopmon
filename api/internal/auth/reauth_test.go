package auth_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/auth"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
)

type sensitiveRequest struct {
	method string
	path   string
	body   any
}

var sensitiveRequests = []sensitiveRequest{
	{http.MethodPost, "/api/auth/change-email", map[string]string{"newEmail": "new@example.com", "currentPassword": "pw"}},
	{http.MethodPost, "/api/auth/change-password", map[string]string{"currentPassword": "pw", "newPassword": "new-password-123"}},
	{http.MethodPost, "/api/auth/delete-user", nil},
	{http.MethodPost, "/api/auth/unlink-account", map[string]string{"providerId": "github"}},
	{http.MethodPost, "/api/auth/link-social", map[string]string{"provider": "github", "callbackURL": "/app/settings"}},
	{http.MethodPost, "/api/auth/passkey/register-options", nil},
	{http.MethodPost, "/api/auth/passkey/register", map[string]string{"challengeKey": "k"}},
	{http.MethodPost, "/api/auth/passkey/delete-passkey", map[string]string{"id": "pk"}},
	{http.MethodDelete, "/api/auth/organizations/org-1", nil},
	{http.MethodPatch, "/api/auth/organizations/org-1/members/user-2", map[string]string{"role": "admin"}},
	{http.MethodPatch, "/api/auth/admin/users/user-2/role", map[string]string{"role": "admin"}},
	{http.MethodPost, "/api/auth/admin/users/user-2/impersonate", nil},
	{http.MethodPost, "/api/auth/sso/register", map[string]string{"organizationId": "org-1", "domain": "example.com", "issuer": "https://idp.example.com", "clientId": "c", "clientSecret": "s", "authorizationEndpoint": "https://idp.example.com/auth", "tokenEndpoint": "https://idp.example.com/token", "jwksEndpoint": "https://idp.example.com/jwks"}},
	{http.MethodPut, "/api/organizations/org-1/sso-providers/provider-1", map[string]string{"domain": "example.com", "issuer": "https://idp.example.com", "clientId": "c", "authorizationEndpoint": "https://idp.example.com/auth", "tokenEndpoint": "https://idp.example.com/token", "jwksEndpoint": "https://idp.example.com/jwks"}},
	{http.MethodDelete, "/api/organizations/org-1/sso-providers/provider-1", nil},
}

func decodeMessage(t *testing.T, resp *http.Response) string {
	t.Helper()
	var body struct {
		Message string `json:"message"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	return body.Message
}

func TestSensitiveActions_RequireRecentSignIn(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Admin User", "admin@example.com", "admin")
	env.SeedUser(t, "user-2", "Other User", "other@example.com", "user")

	// A session from an hour ago is still valid, but too old for these actions.
	_, err := env.Pool.Exec(t.Context(), `UPDATE session SET created_at = NOW() - INTERVAL '1 hour' WHERE user_id = 'user-1'`)
	require.NoError(t, err)

	for _, r := range sensitiveRequests {
		resp := authRequest(t, r.method, env.Server.URL+r.path, token, r.body)
		message := decodeMessage(t, resp)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusForbidden, resp.StatusCode, r.path)
		assert.Equal(t, "recent sign-in required", message, r.path)
		assert.Equal(t, "1", resp.Header.Get(auth.ReauthRequiredHeader), r.path)
	}

	// The session itself keeps working for everything else.
	resp := authRequest(t, http.MethodGet, env.Server.URL+"/api/auth/session", token, nil)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	// Signing in again gives a fresh session that passes the check.
	_, err = env.Pool.Exec(t.Context(), `UPDATE session SET created_at = NOW() WHERE user_id = 'user-1'`)
	require.NoError(t, err)
	resp = authRequest(t, http.MethodPost, env.Server.URL+"/api/auth/passkey/register-options", token, nil)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestSensitiveActions_RefusedWhileImpersonating(t *testing.T) {
	env := testutil.Setup(t)
	env.SeedUser(t, "admin-1", "Admin", "admin@example.com", "admin")
	token := env.SeedUser(t, "user-1", "Target User", "target@example.com", "admin")
	env.SeedUser(t, "user-2", "Other User", "other@example.com", "user")

	// A fresh impersonation session must not be able to take over the account.
	_, err := env.Pool.Exec(t.Context(), `UPDATE session SET impersonated_by = 'admin-1' WHERE user_id = 'user-1'`)
	require.NoError(t, err)

	for _, r := range sensitiveRequests {
		resp := authRequest(t, r.method, env.Server.URL+r.path, token, r.body)
		message := decodeMessage(t, resp)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusForbidden, resp.StatusCode, r.path)
		assert.Equal(t, "not allowed while impersonating a user", message, r.path)
		assert.Empty(t, resp.Header.Get(auth.ReauthRequiredHeader), r.path)
	}
}
