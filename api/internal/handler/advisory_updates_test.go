package handler_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
)

func TestListAdvisoryUpdatesOnlyCoversOwnShops(t *testing.T) {
	env := testutil.Setup(t)
	owner := env.SeedUser(t, "owner", "Owner", "owner@example.com", "user")
	other := env.SeedUser(t, "other", "Other", "other@example.com", "user")
	env.SeedOrganization(t, "org-1", "One", "one", "owner")
	id := env.SeedEnvironment(t, "org-1", env.SeedShop(t, "org-1", "Alpha"), "Production", "https://one.example.com")
	seedAdvisory(t, env.Queries, "CVE-1", []string{"shopware/core"}, true, nil)
	seedAdvisoryMatch(t, env.Queries, int32(id), "CVE-1", "shopware/core", "6.7.8.2")

	get := func(token string) (int, api.AdvisoryUpdates) {
		t.Helper()
		resp, err := http.DefaultClient.Do(env.AuthRequest(t, http.MethodGet, "/api/advisories/updates", token))
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		var body api.AdvisoryUpdates
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
		return resp.StatusCode, body
	}

	status, updates := get(owner)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, 1, updates.AdvisoryCount)
	require.Len(t, updates.Updates, 1)
	assert.Equal(t, "Alpha", updates.Updates[0].Shops[0].ShopName)

	status, updates = get(other)
	assert.Equal(t, http.StatusOK, status)
	assert.Empty(t, updates.Updates)

	status, _ = get("")
	assert.Equal(t, http.StatusUnauthorized, status)
}
