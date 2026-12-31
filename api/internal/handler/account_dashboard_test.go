package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func getDashboard(t *testing.T, env *testutil.TestEnv, token string) api.AccountDashboard {
	t.Helper()
	resp, err := http.DefaultClient.Do(env.AuthRequest(t, http.MethodGet, "/api/account/dashboard", token))
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var dashboard api.AccountDashboard
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&dashboard))
	return dashboard
}

func TestGetAccountDashboard_Unauthenticated(t *testing.T) {
	env := testutil.Setup(t)
	resp, err := testutil.Get(t, env.Server.URL+"/api/account/dashboard")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestGetAccountDashboard(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	env.SeedUser(t, "user-2", "Other User", "other@example.com", "user")
	env.SeedOrganization(t, "org-2", "Other Org", "other-org", "user-2")

	shopA := env.SeedShop(t, "org-1", "Shop A")
	envA := env.SeedEnvironment(t, "org-1", shopA, "Production", "https://a.example.com")
	stagingA := env.SeedEnvironment(t, "org-1", shopA, "Staging", "https://staging.example.com")
	shopB := env.SeedShop(t, "org-1", "Shop B")
	envB := env.SeedEnvironment(t, "org-1", shopB, "Production", "https://b.example.com")
	foreignShop := env.SeedShop(t, "org-2", "Foreign Shop")
	foreignEnv := env.SeedEnvironment(t, "org-2", foreignShop, "Production", "https://c.example.com")

	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := env.Pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	check := func(environmentID int, id, level, key, params string) {
		t.Helper()
		exec(`INSERT INTO environment_check (environment_id, check_id, level, message, message_key, params, source)
			VALUES ($1, $2, $3, 'text', $4, $5::jsonb, 'Test')`, environmentID, id, level, key, params)
	}

	// Same problem with a different current value: one group.
	check(envA, "frosh.php", "yellow", "check.frosh.phpOutdated", `{"current":"8.1","recommended":"8.4"}`)
	check(envB, "frosh.php", "yellow", "check.frosh.phpOutdated", `{"current":"8.2","recommended":"8.4"}`)
	// Overdue tasks are one group, whatever their names.
	check(envA, "task.one", "yellow", "check.task.overdue", `{"name":"one"}`)
	check(envA, "task.two", "yellow", "check.task.overdue", `{"name":"two"}`)
	check(envB, "installer.web", "red", "check.installer.exposed", `{"file":"x"}`)
	// Not shown: ignored, passing, staging, another organization.
	check(envB, "admin.worker", "yellow", "check.worker.enabled", `{}`)
	exec(`UPDATE environment SET ignores = '["admin.worker"]' WHERE id = $1`, envB)
	check(envA, "admin.worker", "green", "check.worker.disabled", `{}`)
	check(stagingA, "shopware.env", "yellow", "check.env.invalid", `{}`)
	check(foreignEnv, "shopware.env", "red", "check.env.invalid", `{}`)

	exec(`INSERT INTO composer_advisory (advisory_id, title, severity) VALUES
		('CVE-1', 'Medium one', 'medium'), ('CVE-2', 'Critical one', 'critical'), ('CVE-3', 'Accepted one', 'high')`)
	check(envA, "security.CVE-1", "red", "check.security.advisoryCve", `{"id":"CVE-1","title":"Medium one"}`)
	check(envB, "security.CVE-1", "red", "check.security.advisoryCve", `{"id":"CVE-1","title":"Medium one"}`)
	check(envA, "security.CVE-2", "red", "check.security.advisoryCve", `{"id":"CVE-2","title":"Critical one"}`)
	check(envB, "security.CVE-2", "green", "check.security.advisoryMitigated", `{"id":"CVE-2","title":"Critical one"}`)
	check(envA, "security.CVE-3", "red", "check.security.advisoryCve", `{"id":"CVE-3","title":"Accepted one"}`)
	exec(`INSERT INTO advisory_suppression (organization_id, shop_id, advisory_id, reason) VALUES ('org-1', $1, 'CVE-3', 'accepted')`, shopA)

	extension := func(environmentID int, name, installed, latest string) {
		t.Helper()
		exec(`INSERT INTO environment_extension (environment_id, name, label, active, version, latest_version, installed)
			VALUES ($1, $2, $2, true, $3, $4, true)`, environmentID, name, installed, latest)
	}
	extension(envA, "Outdated", "1.9.0", "1.10.0")
	extension(envB, "Outdated", "1.8.0", "1.10.0")
	extension(envA, "Ahead", "2.0.0", "1.0.0")
	extension(foreignEnv, "Foreign", "1.0.0", "2.0.0")

	exec(`UPDATE environment SET status = 'red' WHERE id = $1`, envB)
	exec(`INSERT INTO environment_status_event (environment_id, old_status, new_status, created_at)
		VALUES ($1, 'green', 'red', (NOW() AT TIME ZONE 'UTC'))`, envB)
	exec(`UPDATE environment SET created_at = NOW() - interval '90 days'`)

	dashboard := getDashboard(t, env, token)

	require.Len(t, dashboard.Attention, 3)
	assert.Equal(t, 3, dashboard.AttentionTotal)
	assert.Equal(t, "installer.web", dashboard.Attention[0].CheckId)
	assert.Equal(t, "red", dashboard.Attention[0].Level)
	assert.Equal(t, "frosh.php", dashboard.Attention[1].CheckId)
	assert.Equal(t, []int{envA, envB}, dashboard.Attention[1].EnvironmentIds)
	assert.Empty(t, dashboard.Attention[1].Params)
	assert.Equal(t, "tasks", dashboard.Attention[2].Kind)
	assert.Equal(t, []int{envA}, dashboard.Attention[2].EnvironmentIds)

	require.Len(t, dashboard.Advisories, 2)
	assert.Equal(t, 2, dashboard.AdvisoriesTotal)
	assert.Equal(t, "CVE-2", dashboard.Advisories[0].Id)
	assert.Equal(t, []int{envA}, dashboard.Advisories[0].EnvironmentIds)
	assert.Equal(t, "CVE-1", dashboard.Advisories[1].Id)
	assert.Equal(t, []int{envA, envB}, dashboard.Advisories[1].EnvironmentIds)

	assert.Equal(t, 1, dashboard.ExtensionUpdates)

	require.Len(t, dashboard.StatusHistory, 30)
	assert.Equal(t, 2, dashboard.StatusHistory[0].Green)
	today := dashboard.StatusHistory[29]
	assert.Equal(t, 1, today.Red)
	assert.Equal(t, 1, today.Green)
}

func TestGetAccountDashboard_Empty(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")

	dashboard := getDashboard(t, env, token)
	assert.Empty(t, dashboard.Attention)
	assert.NotNil(t, dashboard.Attention)
	assert.Empty(t, dashboard.Advisories)
	assert.Len(t, dashboard.StatusHistory, 30)
}
