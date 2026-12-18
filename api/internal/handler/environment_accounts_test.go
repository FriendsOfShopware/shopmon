package handler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
)

func TestAcknowledgeEnvironmentAccountEvents(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	outsider := env.SeedUser(t, "user-2", "Outsider", "outsider@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	shopID := env.SeedShop(t, "org-1", "Test Shop")
	environmentID := env.SeedEnvironment(t, "org-1", shopID, "My Environment", "https://env.example.com")

	insert := func(accountID string, revision int) int64 {
		var id int64
		require.NoError(t, env.Pool.QueryRow(t.Context(), `
			INSERT INTO environment_account_event (environment_id, account_type, account_id, label, change, level, revision)
			VALUES ($1,'user',$2,'a***@e.de','new_admin_user','red',$3) RETURNING id`, environmentID, accountID, revision).Scan(&id))
		return id
	}
	current, changed := insert("a", 1), insert("b", 2)

	acknowledge := func(t *testing.T, bearer, body string) (int, api.AcknowledgeAccountEventsResult) {
		t.Helper()
		req := testutil.NewRequest(t, "POST",
			fmt.Sprintf("%s/api/environments/%d/account-events/acknowledge", env.Server.URL, environmentID), strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		var result api.AcknowledgeAccountEventsResult
		if resp.StatusCode == http.StatusOK {
			require.NoError(t, json.NewDecoder(resp.Body).Decode(&result))
		}
		return resp.StatusCode, result
	}

	body := fmt.Sprintf(`{"events":[{"id":%d,"revision":1},{"id":%d,"revision":1}],"note":"onboarding"}`, current, changed)

	status, _ := acknowledge(t, outsider, body)
	assert.Equal(t, http.StatusForbidden, status)

	status, _ = acknowledge(t, token, `{"events":[]}`)
	assert.Equal(t, http.StatusBadRequest, status, "an empty selection is a client error")

	status, result := acknowledge(t, token, body)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, api.AcknowledgeAccountEventsResult{Acknowledged: 1, Skipped: 1}, result)
}
