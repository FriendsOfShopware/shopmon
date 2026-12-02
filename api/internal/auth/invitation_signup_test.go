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

// inviteWithSeededOwner creates an organization owned by a seeded user and
// invites email to it, returning the invitation ID.
func inviteWithSeededOwner(t *testing.T, env *testutil.TestEnv, email string) (string, string) {
	t.Helper()
	ownerToken := env.SeedUser(t, "owner-1", "Owner", "owner@example.com", "user")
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

	// Email verification is still required before signing in, and the account
	// keeps the address as the invitee typed it.
	verifyEmail(t, env, "invitee@example.com")
	inviteeToken := signIn(t, env, "invitee@example.com", "password123!")
	require.NotEmpty(t, inviteeToken)

	// The invitation was accepted during signup.
	members := authGet(t, env.Server.URL, "/api/auth/organizations/org-1/members", ownerToken)
	defer func() { _ = members.Body.Close() }()
	require.Equal(t, http.StatusOK, members.StatusCode)
	var list []map[string]any
	require.NoError(t, json.NewDecoder(members.Body).Decode(&list))
	assert.Len(t, list, 2)

	var status string
	require.NoError(t, env.Pool.QueryRow(t.Context(), `SELECT status FROM invitation WHERE id = $1`, invitationID).Scan(&status))
	assert.Equal(t, "accepted", status)

	// The invitation cannot open registration a second time, even with an address
	// variant that slips past the case-sensitive "email in use" check.
	again := postSignUp(t, env, map[string]string{
		"email": "INVITEE@example.com", "password": "password123!", "name": "Again",
		"invitationId": invitationID,
	})
	defer func() { _ = again.Body.Close() }()
	assert.Equal(t, http.StatusBadRequest, again.StatusCode)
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

	succeeded := 0
	for _, status := range statuses {
		if status == http.StatusOK {
			succeeded++
		} else {
			assert.Equal(t, http.StatusBadRequest, status)
		}
	}
	assert.Equal(t, 1, succeeded)

	var users, members int
	require.NoError(t, env.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM "user" WHERE lower(email) = 'invitee@example.com'`).Scan(&users))
	require.NoError(t, env.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM member WHERE organization_id = 'org-1'`).Scan(&members))
	assert.Equal(t, 1, users)
	assert.Equal(t, 2, members) // owner + invitee
}

func TestSignUpEmail_BogusInvitationDoesNotRevealAccounts(t *testing.T) {
	env := testutil.Setup(t, disableRegistration)
	env.SeedUser(t, "existing-1", "Existing", "existing@example.com", "user")

	// Existing and unknown addresses must get the same answer.
	for _, email := range []string{"existing@example.com", "unknown@example.com"} {
		resp := postSignUp(t, env, map[string]string{
			"email": email, "password": "password123!", "name": "Probe",
			"invitationId": "made-up",
		})
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode, email)
	}
}
