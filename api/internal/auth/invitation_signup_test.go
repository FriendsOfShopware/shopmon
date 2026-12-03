package auth_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/friendsofshopware/shopmon/api/internal/config"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func disableRegistration(cfg *config.Config) { cfg.DisableRegistration = true }

// inviteWithSeededOwner creates an organization owned by a seeded instance
// admin and invites email to it, returning the invitation ID.
func inviteWithSeededOwner(t *testing.T, env *testutil.TestEnv, email string) (string, string) {
	t.Helper()
	ownerToken := env.SeedUser(t, "owner-1", "Owner", "owner@example.com", "admin")
	env.SeedOrganization(t, "org-1", "Invite Org", "invite-org", "owner-1")

	resp := authPost(t, env.Server.URL, "/api/auth/organizations/org-1/invitations", ownerToken, map[string]string{
		"email": email,
		"role":  "member",
	})
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decodeJSON(t, resp)["id"].(string), ownerToken
}

func postSignUp(t *testing.T, env *testutil.TestEnv, body map[string]string) *http.Response {
	t.Helper()
	payload, err := json.Marshal(body)
	require.NoError(t, err)
	resp, err := testutil.Post(t, env.Server.URL+"/api/auth/sign-up/email", "application/json", bytes.NewReader(payload))
	require.NoError(t, err)
	return resp
}

func TestSignUpEmail_RegistrationDisabled(t *testing.T) {
	env := testutil.Setup(t, disableRegistration)

	resp := postSignUp(t, env, map[string]string{
		"email": "new@example.com", "password": "password123!", "name": "New User",
	})
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestSignUpEmail_WithInvitationWhileRegistrationDisabled(t *testing.T) {
	env := testutil.Setup(t, disableRegistration)
	// The admin typed the address with capitals; the invitee types it lowercase.
	invitationID, ownerToken := inviteWithSeededOwner(t, env, "Invitee@Example.com")

	resp := postSignUp(t, env, map[string]string{
		"email": "invitee@example.com", "password": "password123!", "name": "Invitee",
		"invitationId": invitationID,
	})
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	// Signup alone grants nothing: the invitation stays pending and there is
	// no membership until the invitee proves control of the mailbox.
	assert.Equal(t, "pending", invitationStatus(t, env, invitationID))
	assert.Len(t, listMembers(t, env, ownerToken), 1)

	// The invitation cannot be used for a second account, even with address
	// variants that slip past the case-sensitive "email in use" check. The
	// answer is the same as for a new account, so it reveals nothing.
	for _, variant := range []string{"INVITEE@example.com", "  invitee@example.com  "} {
		again := postSignUp(t, env, map[string]string{
			"email": variant, "password": "password123!", "name": "Again",
			"invitationId": invitationID,
		})
		_ = again.Body.Close()
		assert.Equal(t, http.StatusOK, again.StatusCode, variant)
	}
	assert.Equal(t, 1, countUsers(t, env, "invitee@example.com"))

	// After verifying the address, the invitee accepts through the regular flow.
	// The account keeps the address as typed; acceptance ignores case.
	verifyEmail(t, env, "invitee@example.com")
	inviteeToken := signIn(t, env, "invitee@example.com", "password123!")
	accept := authPost(t, env.Server.URL, fmt.Sprintf("/api/auth/invitations/%s/accept", invitationID), inviteeToken, nil)
	defer func() { _ = accept.Body.Close() }()
	require.Equal(t, http.StatusOK, accept.StatusCode)

	assert.Equal(t, "accepted", invitationStatus(t, env, invitationID))
	assert.Len(t, listMembers(t, env, ownerToken), 2)

	// The claim is single-use.
	twice := authPost(t, env.Server.URL, fmt.Sprintf("/api/auth/invitations/%s/accept", invitationID), inviteeToken, nil)
	defer func() { _ = twice.Body.Close() }()
	assert.NotEqual(t, http.StatusOK, twice.StatusCode)
}

func countUsers(t *testing.T, env *testutil.TestEnv, email string) int {
	t.Helper()
	var users int
	require.NoError(t, env.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM "user" WHERE lower(trim(email)) = lower($1)`, email).Scan(&users))
	return users
}

func invitationStatus(t *testing.T, env *testutil.TestEnv, invitationID string) string {
	t.Helper()
	var status string
	require.NoError(t, env.Pool.QueryRow(t.Context(), `SELECT status FROM invitation WHERE id = $1`, invitationID).Scan(&status))
	return status
}

func listMembers(t *testing.T, env *testutil.TestEnv, token string) []map[string]any {
	t.Helper()
	resp := authGet(t, env.Server.URL, "/api/auth/organizations/org-1/members", token)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var list []map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&list))
	return list
}

func TestSignUpEmail_InvitationEmailMismatch(t *testing.T) {
	env := testutil.Setup(t, disableRegistration)
	invitationID, _ := inviteWithSeededOwner(t, env, "invitee@example.com")

	resp := postSignUp(t, env, map[string]string{
		"email": "someone-else@example.com", "password": "password123!", "name": "Intruder",
		"invitationId": invitationID,
	})
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	var users int
	require.NoError(t, env.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM "user" WHERE email = 'someone-else@example.com'`).Scan(&users))
	assert.Zero(t, users)
}

func TestSignUpEmail_InvitationFromNonAdminCannotCreateAccount(t *testing.T) {
	env := testutil.Setup(t, disableRegistration)
	memberToken := env.SeedUser(t, "member-1", "Member", "member@example.com", "user")
	env.SeedOrganization(t, "own-org", "Own Org", "own-org", "member-1")

	// A regular user owns an organization and invites a fresh address, e.g. to
	// bring back a banned person. That must not open registration.
	invite := authPost(t, env.Server.URL, "/api/auth/organizations/own-org/invitations", memberToken, map[string]string{
		"email": "fresh@example.com", "role": "member",
	})
	invitationID := decodeJSON(t, invite)["id"].(string)
	_ = invite.Body.Close()

	resp := postSignUp(t, env, map[string]string{
		"email": "fresh@example.com", "password": "password123!", "name": "Fresh",
		"invitationId": invitationID,
	})
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	assert.Zero(t, countUsers(t, env, "fresh@example.com"))
}

func TestSignUpEmail_OpenRegistrationIgnoresInvitation(t *testing.T) {
	env := testutil.Setup(t)

	// With open registration a stale or foreign invitation does not block signup.
	resp := postSignUp(t, env, map[string]string{
		"email": "open@example.com", "password": "password123!", "name": "Open",
		"invitationId": "made-up",
	})
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, 1, countUsers(t, env, "open@example.com"))
}

func TestSignUpEmail_InvalidOrExpiredInvitation(t *testing.T) {
	env := testutil.Setup(t, disableRegistration)
	invitationID, _ := inviteWithSeededOwner(t, env, "invitee@example.com")
	_, err := env.Pool.Exec(t.Context(), `UPDATE invitation SET expires_at = NOW() - INTERVAL '1 hour' WHERE id = $1`, invitationID)
	require.NoError(t, err)

	for name, id := range map[string]string{"expired": invitationID, "unknown": "does-not-exist"} {
		t.Run(name, func(t *testing.T) {
			resp := postSignUp(t, env, map[string]string{
				"email": "invitee@example.com", "password": "password123!", "name": "Invitee",
				"invitationId": id,
			})
			defer func() { _ = resp.Body.Close() }()
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode, fmt.Sprintf("invitation %s", name))
		})
	}
}

func TestSignUpEmail_ConcurrentInvitationSignupsCreateOneAccount(t *testing.T) {
	env := testutil.Setup(t, disableRegistration)
	invitationID, _ := inviteWithSeededOwner(t, env, "invitee@example.com")

	// Casing variants dodge the case-sensitive user email uniqueness, so only
	// the invitation claim can stop the second account.
	emails := []string{"invitee@example.com", "Invitee@example.com", "INVITEE@example.com", "invitee@EXAMPLE.com"}
	statuses := make([]int, len(emails))
	var wg sync.WaitGroup
	for i, email := range emails {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp := postSignUp(t, env, map[string]string{
				"email": email, "password": "password123!", "name": "Invitee",
				"invitationId": invitationID,
			})
			defer func() { _ = resp.Body.Close() }()
			statuses[i] = resp.StatusCode
		}()
	}
	wg.Wait()

	// Every request gets the same answer, but only one account exists.
	for _, status := range statuses {
		assert.Equal(t, http.StatusOK, status)
	}

	var members int
	require.NoError(t, env.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM member WHERE organization_id = 'org-1'`).Scan(&members))
	assert.Equal(t, 1, countUsers(t, env, "invitee@example.com"))
	assert.Equal(t, 1, members) // only the owner: signup does not grant membership
}

func TestSignUpEmail_InvitationDoesNotRevealAccounts(t *testing.T) {
	env := testutil.Setup(t, disableRegistration)
	env.SeedUser(t, "existing-1", "Existing", "existing@example.com", "user")
	ownerToken := env.SeedUser(t, "prober-1", "Prober", "prober@example.com", "admin")
	env.SeedOrganization(t, "probe-org", "Probe Org", "probe-org", "prober-1")

	for _, email := range []string{"existing@example.com", "unused@example.com"} {
		// A made-up invitation is rejected before the address is looked up.
		resp := postSignUp(t, env, map[string]string{
			"email": email, "password": "password123!", "name": "Probe",
			"invitationId": "made-up",
		})
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode, email)

		// Anyone can invite any address to their own organization; signing up
		// from that invitation must not tell existing from unused addresses.
		invite := authPost(t, env.Server.URL, "/api/auth/organizations/probe-org/invitations", ownerToken, map[string]string{
			"email": email, "role": "member",
		})
		invitationID := decodeJSON(t, invite)["id"].(string)
		_ = invite.Body.Close()

		resp = postSignUp(t, env, map[string]string{
			"email": email, "password": "password123!", "name": "Probe",
			"invitationId": invitationID,
		})
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode, email)
	}

	// The existing account was left untouched.
	assert.Equal(t, 1, countUsers(t, env, "existing@example.com"))
	var accounts int
	require.NoError(t, env.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM account WHERE user_id = 'existing-1'`).Scan(&accounts))
	assert.Zero(t, accounts)
}
