package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dashboardRequest sends body as JSON, decodes the answer into out (unless
// nil) and returns the status code.
func dashboardRequest(t *testing.T, env *testutil.TestEnv, token, method, path string, body, out any) int {
	t.Helper()
	encoded, err := json.Marshal(body)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), method, env.Server.URL+"/api"+path, bytes.NewReader(encoded))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	if out != nil {
		require.NoError(t, json.NewDecoder(resp.Body).Decode(out))
	}
	return resp.StatusCode
}

const dashboardsPath = "/organizations/org-1/dashboards"

func TestDashboards(t *testing.T) {
	env := testutil.Setup(t)
	owner := env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	member := env.SeedUser(t, "user-2", "Member", "member@example.com", "user")
	env.SeedMember(t, "org-1", "user-2", "member")
	outsider := env.SeedUser(t, "user-3", "Outsider", "outsider@example.com", "user")
	env.SeedOrganization(t, "org-2", "Other Org", "other-org", "user-3")

	shopA := env.SeedShop(t, "org-1", "Shop A")
	envA := env.SeedEnvironment(t, "org-1", shopA, "Production", "https://a.example.com")
	shopB := env.SeedShop(t, "org-1", "Shop B")
	envB := env.SeedEnvironment(t, "org-1", shopB, "Production", "https://b.example.com")
	foreignShop := env.SeedShop(t, "org-2", "Foreign")

	var list api.DashboardList
	require.Equal(t, 200, dashboardRequest(t, env, member, "GET", dashboardsPath, nil, &list))
	assert.False(t, list.CanManage)
	require.Len(t, list.Dashboards, 1)
	assert.Equal(t, "default", list.Dashboards[0].Id)
	assert.True(t, list.Dashboards[0].AllShops)
	assert.Len(t, list.Dashboards[0].Widgets, 4)

	widgets := []api.DashboardWidget{{Type: "shops", Width: "full"}, {Type: "status", Width: "half"}}
	valid := api.SaveDashboardRequest{Name: " Customer ", ShopIds: []int{shopA}, Widgets: widgets}

	assert.Equal(t, 403, dashboardRequest(t, env, member, "POST", dashboardsPath, valid, nil))
	assert.Equal(t, 403, dashboardRequest(t, env, outsider, "GET", dashboardsPath, nil, nil))
	assert.Equal(t, 403, dashboardRequest(t, env, outsider, "POST", dashboardsPath, valid, nil))

	for name, change := range map[string]struct {
		status int
		apply  func(*api.SaveDashboardRequest)
	}{
		"blank name":   {400, func(r *api.SaveDashboardRequest) { r.Name = "  " }},
		"no shops":     {400, func(r *api.SaveDashboardRequest) { r.ShopIds = []int{} }},
		"no widgets":   {400, func(r *api.SaveDashboardRequest) { r.Widgets = []api.DashboardWidget{} }},
		"twice":        {400, func(r *api.SaveDashboardRequest) { r.Widgets = append(r.Widgets[:1:1], r.Widgets[0]) }},
		"foreign shop": {404, func(r *api.SaveDashboardRequest) { r.ShopIds = []int{shopA, foreignShop} }},
	} {
		request := valid
		change.apply(&request)
		assert.Equal(t, change.status, dashboardRequest(t, env, owner, "POST", dashboardsPath, request, nil), name)
	}

	var created api.CreateDashboardResponse
	require.Equal(t, 201, dashboardRequest(t, env, owner, "POST", dashboardsPath, valid, &created))
	require.Equal(t, 200, dashboardRequest(t, env, owner, "GET", dashboardsPath, nil, &list))
	require.Len(t, list.Dashboards, 2, "rejected requests must leave nothing behind")
	assert.True(t, list.CanManage)
	assert.Equal(t, api.Dashboard{Id: created.Id, Name: "Customer", ShopIds: []int{shopA}, Widgets: widgets}, list.Dashboards[1])

	// The data endpoints follow the dashboard's shops.
	for _, id := range []int{envA, envB} {
		_, err := env.Pool.Exec(t.Context(), `INSERT INTO environment_check (environment_id, check_id, level, message, source) VALUES ($1, 'admin.worker', 'red', 'text', 'Test')`, id)
		require.NoError(t, err)
		_, err = env.Pool.Exec(t.Context(), `INSERT INTO environment_changelog (environment_id, extensions, date) VALUES ($1, '[]', NOW())`, id)
		require.NoError(t, err)
	}
	environments := func(token, id string) []int {
		t.Helper()
		var data api.AccountDashboard
		require.Equal(t, 200, dashboardRequest(t, env, token, "GET", "/account/dashboard?dashboardId="+id, nil, &data))
		if len(data.Tasks) == 0 {
			return nil
		}
		return environmentsOf(data.Tasks[0])
	}
	assert.Equal(t, []int{envA, envB}, environments(member, ""))
	assert.Equal(t, []int{envA, envB}, environments(member, "default"), "the id the list gives to all shops")
	assert.Equal(t, []int{envA}, environments(member, created.Id))
	assert.Empty(t, environments(member, "unknown"))
	assert.Empty(t, environments(outsider, created.Id))
	var changes []api.AccountChangelog
	require.Equal(t, 200, dashboardRequest(t, env, member, "GET", "/account/changelogs?dashboardId="+created.Id, nil, &changes))
	require.Len(t, changes, 1)
	assert.Equal(t, envA, changes[0].EnvironmentId)

	// A failed update keeps the old shops.
	bad := valid
	bad.ShopIds = []int{shopB, foreignShop}
	itemPath := dashboardsPath + "/" + created.Id
	assert.Equal(t, 404, dashboardRequest(t, env, owner, "PUT", itemPath, bad, nil))
	assert.Equal(t, []int{envA}, environments(owner, created.Id))
	assert.Equal(t, 403, dashboardRequest(t, env, member, "PUT", itemPath, valid, nil))
	assert.Equal(t, 403, dashboardRequest(t, env, member, "DELETE", itemPath, nil, nil))
	assert.Equal(t, 404, dashboardRequest(t, env, outsider, "PUT", "/organizations/org-2/dashboards/"+created.Id, api.SaveDashboardRequest{Name: "x", AllShops: true, ShopIds: []int{}, Widgets: widgets}, nil))
	assert.Equal(t, 404, dashboardRequest(t, env, outsider, "DELETE", "/organizations/org-2/dashboards/"+created.Id, nil, nil))

	// Losing its last shop must not turn it into an all-shops dashboard.
	for _, statement := range []string{
		`UPDATE shop SET default_environment_id = NULL WHERE id = $1`,
		`DELETE FROM environment WHERE shop_id = $1`,
		`DELETE FROM shop WHERE id = $1`,
	} {
		_, err := env.Pool.Exec(t.Context(), statement, shopA)
		require.NoError(t, err)
	}
	assert.Empty(t, environments(owner, created.Id))

	all := api.SaveDashboardRequest{Name: "All", AllShops: true, ShopIds: []int{}, Widgets: widgets}
	assert.Equal(t, 204, dashboardRequest(t, env, owner, "PUT", itemPath, all, nil))
	assert.Equal(t, []int{envB}, environments(owner, created.Id))
	assert.Equal(t, 204, dashboardRequest(t, env, owner, "DELETE", itemPath, nil, nil))
	assert.Equal(t, 404, dashboardRequest(t, env, owner, "DELETE", itemPath, nil, nil))
}

func TestDefaultDashboard(t *testing.T) {
	env := testutil.Setup(t)
	owner := env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")

	for _, width := range []string{"half", "third"} {
		request := api.SaveDashboardRequest{ShopIds: []int{}, Widgets: []api.DashboardWidget{{Type: "shops", Width: width}}}
		require.Equal(t, 204, dashboardRequest(t, env, owner, "PUT", dashboardsPath+"/default", request, nil))
		var list api.DashboardList
		require.Equal(t, 200, dashboardRequest(t, env, owner, "GET", dashboardsPath, nil, &list))
		require.Len(t, list.Dashboards, 1)
		assert.Equal(t, "default", list.Dashboards[0].Id)
		assert.True(t, list.Dashboards[0].AllShops)
		assert.Equal(t, request.Widgets, list.Dashboards[0].Widgets)
	}

	// Its saved layout does not use up one of the 50 dashboards.
	_, err := env.Pool.Exec(t.Context(), `INSERT INTO dashboard (id, organization_id, name, all_shops, widgets)
		SELECT 'd' || n, 'org-1', 'D', true, '[]' FROM generate_series(1, 49) n`)
	require.NoError(t, err)
	last := api.SaveDashboardRequest{Name: "Last", AllShops: true, ShopIds: []int{}, Widgets: []api.DashboardWidget{{Type: "shops", Width: "full"}}}
	assert.Equal(t, 201, dashboardRequest(t, env, owner, "POST", dashboardsPath, last, nil))
	assert.Equal(t, 400, dashboardRequest(t, env, owner, "POST", dashboardsPath, last, nil))

	require.Equal(t, 204, dashboardRequest(t, env, owner, "DELETE", dashboardsPath+"/default", nil, nil))
	var list api.DashboardList
	require.Equal(t, 200, dashboardRequest(t, env, owner, "GET", dashboardsPath, nil, &list))
	assert.Len(t, list.Dashboards[0].Widgets, 4)
}
