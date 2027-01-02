package exposure_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/exposure"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
)

type fixture struct {
	*testutil.TestEnv
	alpha, beta int
}

func newFixture(t *testing.T) *fixture {
	env := testutil.SetupDB(t)
	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Org One", "org-one", "user-1")
	f := &fixture{TestEnv: env}
	f.alpha = f.shop(t, "org-1", "Alpha", "6.7.8.0")
	f.beta = f.shop(t, "org-1", "Beta", "6.7.10.0")
	f.exec(t, `INSERT INTO security_plugin_coverage (plugin_branch, ghsa_count) VALUES ('4', 9)`)
	return f
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.Pool.Exec(context.Background(), sql, args...)
	require.NoError(t, err)
}

func (f *fixture) shop(t *testing.T, org, name, shopwareVersion string) int {
	t.Helper()
	id := f.SeedEnvironment(t, org, f.SeedShop(t, org, name), "Production", "https://example.com")
	f.exec(t, `UPDATE environment SET shopware_version = $2 WHERE id = $1`, id, shopwareVersion)
	return id
}

func (f *fixture) advisory(t *testing.T, id, severity, patched string) {
	t.Helper()
	f.exec(t, `INSERT INTO composer_advisory (advisory_id, title, cve, ghsa_id, severity, first_patched_versions)
		VALUES ($1, 'Title of ' || $1, $1, 'GHSA-' || $1, $2, jsonb_build_object('6.7', $3::text))`, id, severity, patched)
}

func (f *fixture) match(t *testing.T, id, pkg, installed, affected string, shop int) {
	t.Helper()
	f.exec(t, `INSERT INTO environment_sbom_component (environment_id, package_name, version) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, shop, pkg, installed)
	f.exec(t, `INSERT INTO environment_advisory_match (environment_id, advisory_id, package_name, installed_version, affected_versions)
		VALUES ($1, $2, $3, $4, $5)`, shop, id, pkg, installed, affected)
}

func (f *fixture) updates(t *testing.T) api.AdvisoryUpdates {
	t.Helper()
	updates, err := exposure.LoadUpdates(context.Background(), f.Queries, []string{"org-1"})
	require.NoError(t, err)
	return updates
}

func advisoryIDs(advisories []api.DashboardAdvisory) []string {
	var ids []string
	for _, a := range advisories {
		ids = append(ids, a.Id)
	}
	return ids
}

func shopNames(shops []api.AdvisoryUpdateShop) []string {
	var names []string
	for _, s := range shops {
		names = append(names, s.ShopName)
	}
	return names
}

func TestUpdatesGroupAdvisoriesAndPutUrgentOnesFirst(t *testing.T) {
	f := newFixture(t)
	f.advisory(t, "SYMFONY-1", "high", "")
	f.match(t, "SYMFONY-1", "symfony/http-kernel", "v7.4.1", ">=7.4.0,<7.4.9", f.alpha)
	f.advisory(t, "SYMFONY-2", "critical", "")
	f.exec(t, `UPDATE composer_advisory SET severity_override = 'medium' WHERE advisory_id = 'SYMFONY-2'`)
	f.match(t, "SYMFONY-2", "symfony/mime", "v7.4.3", ">=7.4.0,<7.4.27", f.alpha)
	f.advisory(t, "POLYFILL", "low", "")
	f.match(t, "POLYFILL", "symfony/polyfill-intl-idn", "v1.30.0", "<1.31.0", f.alpha)
	f.advisory(t, "NO-FIX", "low", "")
	f.match(t, "NO-FIX", "phpseclib/phpseclib", "3.0.50", "<=3.0.52", f.alpha)
	f.advisory(t, "CORE-LOW", "low", "6.7.10.1")
	f.match(t, "CORE-LOW", "shopware/core", "6.7.10.0", "<6.7.10.1", f.beta)
	f.advisory(t, "CORE-HIGH", "high", "6.7.17.1")
	f.match(t, "CORE-HIGH", "shopware/core", "6.7.10.0", "<6.7.17.1", f.beta)
	f.match(t, "CORE-HIGH", "shopware/core", "6.7.8.0", "<6.7.17.1", f.alpha)
	f.match(t, "CORE-HIGH", "shopware/storefront", "6.7.8.0", "<6.7.17.1", f.alpha)

	result := f.updates(t)
	assert.Equal(t, 6, result.AdvisoryCount)
	require.Len(t, result.Updates, 4)

	shopware := result.Updates[0]
	assert.Equal(t, "Shopware", shopware.Subject)
	assert.True(t, shopware.Urgent)
	assert.Equal(t, "6.7.17.1", *shopware.TargetVersion)
	assert.Equal(t, []string{"CORE-HIGH", "CORE-LOW"}, advisoryIDs(shopware.Advisories))
	assert.Equal(t, []string{"Alpha", "Beta"}, shopNames(shopware.Shops), "oldest version first")
	assert.Empty(t, shopware.Packages)
	assert.Nil(t, shopware.Plugin)

	symfony := result.Updates[1]
	assert.Equal(t, "Symfony", symfony.Subject)
	assert.False(t, symfony.Urgent, "the admin's severity counts")
	assert.Equal(t, "7.4.27", *symfony.TargetVersion)
	assert.Equal(t, []string{"symfony/http-kernel", "symfony/mime"}, symfony.Packages)
	assert.Equal(t, "v7.4.1", symfony.Shops[0].InstalledVersion)

	assert.Equal(t, "phpseclib/phpseclib", result.Updates[2].Subject)
	assert.Nil(t, result.Updates[2].TargetVersion)
	assert.Equal(t, "symfony/polyfill-intl-idn", result.Updates[3].Subject)
}

func TestUpdatesKnowWhatTheSecurityPluginFixes(t *testing.T) {
	f := newFixture(t)
	for _, id := range []string{"BOTH", "OLDER", "CORE-ONLY"} {
		f.advisory(t, id, "high", "6.7.17.1")
		f.match(t, id, "shopware/core", "6.7.8.0", "<6.7.17.1", f.alpha)
		f.match(t, id, "shopware/core", "6.7.10.0", "<6.7.17.1", f.beta)
	}
	f.exec(t, `INSERT INTO security_plugin_fix (ghsa_id, plugin_branch, plugin_version) VALUES ('GHSA-BOTH', '4', '4.0.12'), ('GHSA-OLDER', '4', '4.0.5')`)
	f.exec(t, `INSERT INTO environment_extension (environment_id, name, label, active, version, installed) VALUES ($1, 'SwagPlatformSecurity', 'Security', true, '4.0.6', true)`, f.beta)

	result := f.updates(t)
	require.Len(t, result.Updates, 1)
	require.NotNil(t, result.Updates[0].Plugin)
	assert.Equal(t, api.AdvisoryPluginAlternative{Version: "4.0.12", AdvisoryCount: 2}, *result.Updates[0].Plugin)
	assert.Equal(t, 3, result.AdvisoryCount)
	assert.Equal(t, []string{"OLDER"}, advisoryIDs(result.Protected.Advisories))
	assert.Equal(t, []string{"Beta"}, shopNames(result.Protected.Shops))
}

func TestUpdatesLeaveOutAcceptedIgnoredAndForeign(t *testing.T) {
	f := newFixture(t)
	f.SeedUser(t, "user-2", "Other", "other@example.com", "user")
	f.SeedOrganization(t, "org-2", "Org Two", "org-two", "user-2")
	gamma := f.shop(t, "org-2", "Gamma", "6.7.8.0")
	for _, id := range []string{"ACCEPTED", "IGNORED", "HIDDEN", "TOLD"} {
		f.advisory(t, id, "high", "6.7.17.1")
		f.match(t, id, "shopware/core", "6.7.8.0", "<6.7.17.1", f.alpha)
		f.match(t, id, "shopware/core", "6.7.8.0", "<6.7.17.1", gamma)
	}
	f.exec(t, `INSERT INTO advisory_suppression (organization_id, shop_id, advisory_id, reason, created_by, created_at)
		SELECT organization_id, shop_id, 'ACCEPTED', 'behind a firewall', 'user-1', NOW() FROM environment WHERE id = $1`, f.alpha)
	f.exec(t, `UPDATE environment SET ignores = '["security.IGNORED"]' WHERE id = $1`, f.alpha)
	f.exec(t, `UPDATE composer_advisory SET is_visible = false WHERE advisory_id = 'HIDDEN'`)
	f.exec(t, `INSERT INTO environment_advisory_notified (environment_id, advisory_id, notified_at, kind) VALUES ($1, 'TOLD', NOW(), 'urgent')`, f.alpha)

	result := f.updates(t)
	require.Len(t, result.Updates, 1)
	assert.Equal(t, []string{"TOLD"}, advisoryIDs(result.Updates[0].Advisories), "stays listed after its alert")
	assert.Equal(t, []string{"Alpha"}, shopNames(result.Updates[0].Shops))
	assert.Equal(t, 1, result.ShopsWithoutPackages, "Beta reports none, Gamma belongs to others")
}
