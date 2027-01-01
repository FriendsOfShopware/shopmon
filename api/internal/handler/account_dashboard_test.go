package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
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
	check(envA, "frosh.PHP Version", "yellow", "check.frosh.PHP Version", `{"current":"8.1","recommended":"8.4"}`)
	check(envB, "frosh.PHP Version", "yellow", "check.frosh.PHP Version", `{"current":"8.2","recommended":"8.4"}`)
	// Overdue tasks are one group, whatever their names.
	check(envA, "task.one", "yellow", "check.task.overdue", `{"name":"one"}`)
	check(envA, "task.two", "yellow", "check.task.overdue", `{"name":"two"}`)
	check(envB, "installer.web_installer", "red", "check.installer.exposed", `{"file":"x"}`)
	// Not shown: ignored, passing, staging, another organization.
	check(envB, "admin.worker", "yellow", "check.worker.enabled", `{}`)
	exec(`UPDATE environment SET ignores = '["admin.worker"]' WHERE id = $1`, envB)
	check(envA, "admin.worker", "green", "check.worker.disabled", `{}`)
	check(stagingA, "shopware.env", "yellow", "check.env.invalid", `{}`)
	check(foreignEnv, "shopware.env", "red", "check.env.invalid", `{}`)

	exec(`INSERT INTO composer_advisory (advisory_id, title, severity, first_patched_versions) VALUES
		('CVE-1', 'Medium one', 'medium', '{"6.6":"6.6.10.18"}'), ('CVE-2', 'Critical one', 'critical', '{"6.6":"6.6.10.2"}'), ('CVE-3', 'Accepted one', 'high', '{}')`)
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

	// envA cannot be read any more; envB is down, which covers that as well.
	exec(`UPDATE environment SET shopware_version = '6.6.1.0'`)
	exec(`UPDATE environment SET connection_issue_count = 3 WHERE id = ANY($1)`, []int{envA, envB, foreignEnv, stagingA})
	exec(`INSERT INTO environment_check (environment_id, check_id, level, message, source) VALUES
		($1, 'uptime.down', 'red', 'Down', 'Uptime'), ($2, 'uptime.down', 'red', 'Down', 'Uptime')`, envB, stagingA)
	exec(`INSERT INTO environment_uptime_incident (environment_id, started_at, resolved_at) VALUES
		($1, '2026-01-01', '2026-01-02'), ($1, '2026-02-01', NULL)`, envB)

	type summary struct {
		urgency, kind, subject string
		environments           []int
	}
	dashboard := getDashboard(t, env, token)
	got := make([]summary, len(dashboard.Tasks))
	for i, task := range dashboard.Tasks {
		got[i] = summary{task.Urgency, task.Kind, task.Subject + task.Action, environmentsOf(task)}
	}
	assert.Equal(t, []summary{
		{"today", "outage", "", []int{envB}},
		{"today", "connection", "", []int{envA}},
		{"today", "shopwareUpdate", "6.6", []int{envA, envB}},
		{"today", "check", "webInstaller", []int{envB}},
		{"soon", "check", "phpVersion", []int{envA, envB}},
		{"soon", "tasks", "", []int{envA}},
		{"later", "extensionUpdates", "", []int{envA, envB}},
	}, got)

	assert.Equal(t, "2026-02-01", dashboard.Tasks[0].Since.Format("2006-01-02"))
	update := dashboard.Tasks[2]
	assert.Equal(t, "6.6.10.18", *update.TargetVersion)
	require.Len(t, update.Advisories, 2)
	assert.Equal(t, "CVE-2", update.Advisories[0].Id, "worst first")
	assert.Equal(t, api.DashboardTaskDetail{EnvironmentId: envA, Current: "8.1", Recommended: "8.4"}, dashboard.Tasks[4].Details[0])
	assert.Equal(t, api.DashboardTaskDetail{EnvironmentId: envA, Name: "Outdated", Current: "1.9.0", Recommended: "1.10.0"}, dashboard.Tasks[6].Details[0])
}

func TestGetAccountDashboard_Empty(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")

	dashboard := getDashboard(t, env, token)
	assert.Empty(t, dashboard.Tasks)
	assert.NotNil(t, dashboard.Tasks)
}

func environmentsOf(task api.DashboardTask) []int {
	var ids []int
	for _, detail := range task.Details {
		if !slices.Contains(ids, detail.EnvironmentId) {
			ids = append(ids, detail.EnvironmentId)
		}
	}
	return ids
}
