package auth_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/friendsofshopware/shopmon/api/internal/testutil"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// registerProviderViaAPI registers an SSO provider through the public API, the
// way any signed-in organization owner can.
func registerProviderViaAPI(t *testing.T, env *testutil.TestEnv, token, orgID, domain string) *http.Response {
	t.Helper()
	return authPost(t, env.Server.URL, "/api/auth/sso/register", token, map[string]string{
		"organizationId": orgID, "domain": domain, "issuer": "https://idp.example.com",
		"clientId": "test-client-id", "clientSecret": "secret",
		"authorizationEndpoint": "https://idp.example.com/authorize",
		"tokenEndpoint":         "https://idp.example.com/token",
		"jwksEndpoint":          "https://idp.example.com/jwks",
	})
}

func listProviders(t *testing.T, env *testutil.TestEnv, token, orgID string) []map[string]any {
	t.Helper()
	resp := authGet(t, env.Server.URL, fmt.Sprintf("/api/organizations/%s/sso-providers", orgID), token)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var providers []map[string]any
	require.NoError(t, decodeInto(resp, &providers))
	return providers
}

func verifyProvider(t *testing.T, env *testutil.TestEnv, token, orgID, providerID string) *http.Response {
	t.Helper()
	return authPost(t, env.Server.URL, fmt.Sprintf("/api/organizations/%s/sso-providers/%s/verify-domain", orgID, providerID), token, nil)
}

func signInSSOStatus(t *testing.T, env *testutil.TestEnv, email string) int {
	t.Helper()
	resp := authPost(t, env.Server.URL, "/api/auth/sign-in/sso", "", map[string]string{
		"email": email, "callbackURL": "http://localhost:3000/dashboard",
	})
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestSSODomain_RequiresDNSVerificationBeforeSignIn(t *testing.T) {
	env := testutil.Setup(t)
	owner := signUp(t, env, "owner@acme.example", "password123!", "Owner")
	orgID := createOrg(t, env.Server.URL, owner, "Acme")["id"].(string)

	resp := registerProviderViaAPI(t, env, owner, orgID, "Acme.Example")
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	providers := listProviders(t, env, owner, orgID)
	require.Len(t, providers, 1)
	provider := providers[0]
	providerID := provider["id"].(string)
	assert.Equal(t, "acme.example", provider["domain"], "domain is normalized")
	assert.Equal(t, false, provider["domainVerified"])
	assert.Equal(t, "_shopmon-verification.acme.example", provider["verificationRecordName"])
	assert.NotEqual(t, "sso-acme.example", providerID, "provider ID must not be derived from the domain")

	// Unverified providers cannot be used for sign-in.
	assert.Equal(t, http.StatusNotFound, signInSSOStatus(t, env, "someone@acme.example"))

	// Verification fails until the TXT record exists with the right value.
	resp = verifyProvider(t, env, owner, orgID, providerID)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	env.DNS.SetTXT("_shopmon-verification.acme.example", "shopmon-verification=wrong")
	resp = verifyProvider(t, env, owner, orgID, providerID)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	env.DNS.SetTXT("_shopmon-verification.acme.example", "v=spf1 -all", provider["verificationRecordValue"].(string))
	resp = verifyProvider(t, env, owner, orgID, providerID)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	assert.Equal(t, true, listProviders(t, env, owner, orgID)[0]["domainVerified"])
	assert.Equal(t, http.StatusOK, signInSSOStatus(t, env, "someone@acme.example"))
}

func TestSSODomain_VerifyRequiresAdmin(t *testing.T) {
	env := testutil.Setup(t)
	owner := signUp(t, env, "owner@acme.example", "password123!", "Owner")
	orgID := createOrg(t, env.Server.URL, owner, "Acme")["id"].(string)
	resp := registerProviderViaAPI(t, env, owner, orgID, "acme.example")
	_ = resp.Body.Close()
	providerID := listProviders(t, env, owner, orgID)[0]["id"].(string)

	outsider := signUp(t, env, "mallory@evil.example", "password123!", "Mallory")
	resp = verifyProvider(t, env, outsider, orgID, providerID)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)

	// Another org's admin cannot verify it through their own org either.
	otherOrg := createOrg(t, env.Server.URL, outsider, "Evil")["id"].(string)
	resp = verifyProvider(t, env, outsider, otherOrg, providerID)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestSSODomain_RejectsPublicAndInvalidDomains(t *testing.T) {
	env := testutil.Setup(t)
	owner := signUp(t, env, "owner@acme.example", "password123!", "Owner")
	orgID := createOrg(t, env.Server.URL, owner, "Acme")["id"].(string)

	for _, domain := range []string{"gmail.com", "Outlook.com", "localhost", "evil.example/path", "a@b.example", ""} {
		resp := registerProviderViaAPI(t, env, owner, orgID, domain)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode, domain)
	}
	assert.Empty(t, listProviders(t, env, owner, orgID))
}

func TestSSODomain_OnlyOneOrganizationPerVerifiedDomain(t *testing.T) {
	env := testutil.Setup(t)
	owner := signUp(t, env, "owner@acme.example", "password123!", "Owner")
	orgID := createOrg(t, env.Server.URL, owner, "Acme")["id"].(string)

	// An attacker claims the domain first. Without DNS control the claim is
	// inert, and it must not block the real owner.
	attacker := signUp(t, env, "mallory@evil.example", "password123!", "Mallory")
	attackerOrg := createOrg(t, env.Server.URL, attacker, "Evil")["id"].(string)
	resp := registerProviderViaAPI(t, env, attacker, attackerOrg, "acme.example")
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	attackerProvider := listProviders(t, env, attacker, attackerOrg)[0]

	resp = registerProviderViaAPI(t, env, owner, orgID, "acme.example")
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode, "an unverified claim must not block the domain owner")
	ownerProvider := listProviders(t, env, owner, orgID)[0]
	assert.NotEqual(t, attackerProvider["verificationRecordValue"], ownerProvider["verificationRecordValue"])

	// The real owner publishes their token; the attacker's token is not in DNS.
	env.DNS.SetTXT("_shopmon-verification.acme.example", ownerProvider["verificationRecordValue"].(string))
	resp = verifyProvider(t, env, attacker, attackerOrg, attackerProvider["id"].(string))
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	resp = verifyProvider(t, env, owner, orgID, ownerProvider["id"].(string))
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	// Even if both tokens were published, a second org cannot verify the domain.
	env.DNS.SetTXT("_shopmon-verification.acme.example",
		ownerProvider["verificationRecordValue"].(string), attackerProvider["verificationRecordValue"].(string))
	resp = verifyProvider(t, env, attacker, attackerOrg, attackerProvider["id"].(string))
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusConflict, resp.StatusCode)

	// And no new provider can be created for an already verified domain.
	resp = registerProviderViaAPI(t, env, attacker, attackerOrg, "acme.example")
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusConflict, resp.StatusCode)
}

func TestSSODomain_ChangingDomainDropsVerification(t *testing.T) {
	env := testutil.Setup(t)
	owner := signUp(t, env, "owner@acme.example", "password123!", "Owner")
	orgID := createOrg(t, env.Server.URL, owner, "Acme")["id"].(string)
	resp := registerProviderViaAPI(t, env, owner, orgID, "acme.example")
	_ = resp.Body.Close()
	provider := listProviders(t, env, owner, orgID)[0]
	providerID := provider["id"].(string)
	env.DNS.SetTXT("_shopmon-verification.acme.example", provider["verificationRecordValue"].(string))
	resp = verifyProvider(t, env, owner, orgID, providerID)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	update := func(domain string) {
		resp := authRequest(t, "PUT", env.Server.URL+fmt.Sprintf("/api/organizations/%s/sso-providers/%s", orgID, providerID), owner, map[string]string{
			"domain": domain, "issuer": "https://idp.example.com", "clientId": "test-client-id",
			"authorizationEndpoint": "https://idp.example.com/authorize",
			"tokenEndpoint":         "https://idp.example.com/token",
			"jwksEndpoint":          "https://idp.example.com/jwks",
		})
		_ = resp.Body.Close()
		require.Equal(t, http.StatusNoContent, resp.StatusCode)
	}

	// Saving other settings keeps the verification.
	update("ACME.example")
	assert.Equal(t, true, listProviders(t, env, owner, orgID)[0]["domainVerified"])

	// Moving to another domain drops it and issues a new token.
	update("victim.example")
	moved := listProviders(t, env, owner, orgID)[0]
	assert.Equal(t, false, moved["domainVerified"])
	assert.NotEqual(t, provider["verificationRecordValue"], moved["verificationRecordValue"])
	assert.Equal(t, http.StatusNotFound, signInSSOStatus(t, env, "cfo@victim.example"))
	assert.Equal(t, http.StatusNotFound, signInSSOStatus(t, env, "cfo@acme.example"))
}

// TestSSOCallback_RejectsEmailOutsideProviderDomain covers the takeover where an
// organization's IdP mints an identity for an address it does not own, then
// uses it to accept an invitation sent to that address.
func TestSSOCallback_RejectsEmailOutsideProviderDomain(t *testing.T) {
	idp := mockOIDCProvider(t)
	defer idp.server.Close()

	env := testutil.Setup(t)
	createOrgWithSSO(t, env, idp.server.URL)
	idp.overrideClaims = func(claims jwt.MapClaims) { claims["email"] = "cfo@victim.example" }

	state, nonce := initiateSSO(t, env.Server.URL, "anyone@testcorp.com")
	idp.currentNonce = nonce
	resp, err := testutil.Get(t, fmt.Sprintf("%s/api/auth/sso/callback/testcorp-oidc?code=valid-code&state=%s",
		env.Server.URL, url.QueryEscape(state)))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)

	var users int
	require.NoError(t, env.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM "user" WHERE email = 'cfo@victim.example'`).Scan(&users))
	assert.Zero(t, users)
}

func TestSSOCallback_RejectsSubdomainEmail(t *testing.T) {
	idp := mockOIDCProvider(t)
	defer idp.server.Close()

	env := testutil.Setup(t)
	createOrgWithSSO(t, env, idp.server.URL)
	idp.overrideClaims = func(claims jwt.MapClaims) { claims["email"] = "user@evil.testcorp.com" }

	state, nonce := initiateSSO(t, env.Server.URL, "anyone@testcorp.com")
	idp.currentNonce = nonce
	resp, err := testutil.Get(t, fmt.Sprintf("%s/api/auth/sso/callback/testcorp-oidc?code=valid-code&state=%s",
		env.Server.URL, url.QueryEscape(state)))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestSSOCallback_RejectsProviderThatLostVerification(t *testing.T) {
	idp := mockOIDCProvider(t)
	defer idp.server.Close()

	env := testutil.Setup(t)
	createOrgWithSSO(t, env, idp.server.URL)

	state, nonce := initiateSSO(t, env.Server.URL, "ssouser@testcorp.com")
	idp.currentNonce = nonce
	_, err := env.Pool.Exec(t.Context(), `UPDATE sso_provider SET domain_verified_at = NULL WHERE provider_id = 'testcorp-oidc'`)
	require.NoError(t, err)

	resp, err := testutil.Get(t, fmt.Sprintf("%s/api/auth/sso/callback/testcorp-oidc?code=valid-code&state=%s",
		env.Server.URL, url.QueryEscape(state)))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestSignInSSO_UnverifiedProvider(t *testing.T) {
	idp := mockOIDCProvider(t)
	defer idp.server.Close()

	env := testutil.Setup(t)
	createOrgWithSSO(t, env, idp.server.URL)
	_, err := env.Pool.Exec(t.Context(), `UPDATE sso_provider SET domain_verified_at = NULL`)
	require.NoError(t, err)

	assert.Equal(t, http.StatusNotFound, signInSSOStatus(t, env, "ssouser@testcorp.com"))
}

func decodeInto(resp *http.Response, target any) error {
	return json.NewDecoder(resp.Body).Decode(target)
}
