package advisory

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/shyim/go-mailer/mailertest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/crypto"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/mail"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
)

func TestAdvisoryPublicIDPrefersCVE(t *testing.T) {
	cve, ghsa := "CVE-2026-1234", "GHSA-xxxx"
	assert.Equal(t, "CVE-2026-1234", advisoryPublicID(&cve, &ghsa, "PKSA-1"))
	assert.Equal(t, "GHSA-xxxx", advisoryPublicID(nil, &ghsa, "PKSA-1"))
	assert.Equal(t, "PKSA-1", advisoryPublicID(nil, nil, "PKSA-1"))
}

func TestRecommendedFixPrefersAdminUpgrade(t *testing.T) {
	upgrade := "6.7.10.1"
	patched := json.RawMessage(`{"6.6":"6.6.10.18","6.7":"6.7.9.0"}`)
	assert.Equal(t, "6.7.10.1", recommendedFix(&upgrade, patched, "6.7.8.0"))
	assert.Equal(t, "6.7.9.0", recommendedFix(nil, patched, "6.7.8.0"))
	assert.Equal(t, "6.6.10.18", recommendedFix(nil, patched, "6.6.1.0"))
}

// alertFixture is an organization whose owner watches two shops.
type alertFixture struct {
	*testutil.TestEnv
	svc    *Service
	mails  *mailertest.RecordingTransport
	poster *testutil.DestinationRecorder
	shops  [2]int32
}

func newAlertFixture(t *testing.T) *alertFixture {
	env := testutil.SetupDB(t)
	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Org One", "org-one", "user-1")
	f := &alertFixture{TestEnv: env, mails: mailertest.NewRecordingTransport(""), poster: &testutil.DestinationRecorder{}}
	for i, name := range []string{"Alpha", "Beta"} {
		shopID := env.SeedShop(t, "org-1", name)
		f.shops[i] = int32(env.SeedEnvironment(t, "org-1", shopID, "Production", "https://example.com"))
		f.exec(t, `UPDATE environment SET shopware_version = '6.7.8.0' WHERE id = $1`, f.shops[i])
		f.subscribe(t, "user-1", f.shops[i])
	}
	sender, err := mail.NewServiceWithTransport(f.mails, "noreply@shopmon.test", "", "https://app.shopmon.test")
	require.NoError(t, err)
	f.svc = &Service{pool: env.Pool, queries: env.Queries, notifier: notify.NewDispatcher(env.Queries, sender, notify.DestinationConfig{
		AppSecret: env.Cfg.AppSecret, Poster: f.poster,
	})}
	return f
}

func (f *alertFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.Pool.Exec(context.Background(), sql, args...)
	require.NoError(t, err)
}

func (f *alertFixture) subscribe(t *testing.T, userID string, environmentID int32) {
	t.Helper()
	require.NoError(t, f.Queries.SubscribeEnvironment(context.Background(), queries.SubscribeEnvironmentParams{
		UserID: userID, ScopeID: strconv.Itoa(int(environmentID)),
	}))
}

func (f *alertFixture) prefer(t *testing.T, eventType, channel string, enabled bool) {
	t.Helper()
	require.NoError(t, f.Queries.UpsertNotificationPreference(context.Background(), queries.UpsertNotificationPreferenceParams{
		UserID: "user-1", ScopeType: "global", EventType: eventType, Channel: channel, Enabled: enabled, Config: []byte("{}"),
	}))
}

// match adds an advisory that affects the installed version in the shops.
func (f *alertFixture) match(t *testing.T, id, severity, pkg, installed, affected string, shops ...int32) {
	t.Helper()
	f.exec(t, `INSERT INTO composer_advisory (advisory_id, title, cve, ghsa_id, severity, first_patched_versions)
		VALUES ($1, 'Title of ' || $1, $1, 'GHSA-' || $1, $2, '{"6.7":"6.7.10.1"}')`, id, severity)
	f.exec(t, `INSERT INTO composer_advisory_package (advisory_id, package_name, affected_versions) VALUES ($1, $2, $3)`, id, pkg, affected)
	for _, shop := range shops {
		f.exec(t, `INSERT INTO environment_sbom_component (environment_id, package_name, version) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, shop, pkg, installed)
	}
}

func (f *alertFixture) core(t *testing.T, id, severity string, shops ...int32) {
	t.Helper()
	f.match(t, id, severity, "shopware/core", "6.7.8.0", ">=6.7.0.0,<6.7.10.1", shops...)
}

func (f *alertFixture) twig(t *testing.T, id, severity string, shops ...int32) {
	t.Helper()
	f.match(t, id, severity, "twig/twig", "v3.20.0", ">=3.0.0,<3.32.1", shops...)
}

func (f *alertFixture) rematch(t *testing.T) {
	t.Helper()
	_, err := f.svc.rematchEnvironments(context.Background())
	require.NoError(t, err)
}

func (f *alertFixture) lastMail(t *testing.T) string {
	t.Helper()
	sent, ok := f.mails.Last()
	require.True(t, ok)
	return unfoldQuotedPrintable(sent.Bytes())
}

func (f *alertFixture) inbox(t *testing.T) []queries.UserNotification {
	t.Helper()
	rows, err := f.Queries.ListNotifications(context.Background(), "user-1")
	require.NoError(t, err)
	return rows
}

// Urgent advisories are sent once for all shops. The others wait for the
// weekly summary, which comes once too.
func TestUrgentAlertAndWeeklySummary(t *testing.T) {
	f := newAlertFixture(t)
	a, b := f.shops[0], f.shops[1]
	f.core(t, "CVE-CORE-HIGH", "high", a, b)
	f.core(t, "CVE-CORE-MEDIUM", "medium", a, b)
	f.twig(t, "CVE-TWIG-CRITICAL", "critical", a)
	f.twig(t, "CVE-TWIG-HIGH", "high", a)
	f.twig(t, "CVE-TWIG-LOW", "low", a)

	f.rematch(t)
	f.rematch(t)
	mailertest.AssertEmailCount(t, f.mails, 1)
	alert := f.lastMail(t)
	assert.Contains(t, alert, "Urgent")
	assert.Contains(t, alert, "New urgent advisories: 2.")
	assert.Contains(t, alert, "Critical: Title of CVE-TWIG-CRITICAL (CVE-TWIG-CRITICAL) — twig/twig in Alpha · Production")
	assert.Contains(t, alert, "shopware/core in Alpha · Production, Beta · Production")
	assert.NotContains(t, alert, "CVE-TWIG-HIGH")
	assert.NotContains(t, alert, "CVE-CORE-MEDIUM")
	assert.Contains(t, alert, "https://app.shopmon.test/app/advisories")

	require.NoError(t, f.svc.SendSummary(context.Background()))
	require.NoError(t, f.svc.SendSummary(context.Background()))
	mailertest.AssertEmailCount(t, f.mails, 2)
	summary := f.lastMail(t)
	assert.Contains(t, summary, "security summary for")
	assert.Contains(t, summary, "New advisories since the last summary: 3.")
	assert.Contains(t, summary, "Update twig/twig to 3.32.1. Advisories: 2, highest severity: High, affected: Alpha · Production")
	assert.Contains(t, summary, "Update Shopware to 6.7.10.1. Advisories: 1, highest severity: Medium, affected: Alpha · Production, Beta · Production")
	assert.NotContains(t, summary, "CRITICAL")
	require.Len(t, f.inbox(t), 2)

	// Leaving the organization also removes messages about several shops.
	require.NoError(t, f.Queries.DeleteUserOrgNotifications(context.Background(), queries.DeleteUserOrgNotificationsParams{UserID: "user-1", OrganizationID: "org-1"}))
	assert.Empty(t, f.inbox(t))
}

func TestUrgentAlertForOneShopNamesTheFix(t *testing.T) {
	f := newAlertFixture(t)
	f.core(t, "CVE-1", "high", f.shops[0])
	f.rematch(t)

	body := f.lastMail(t)
	assert.Contains(t, body, "Alpha · Production")
	assert.Contains(t, body, "High: Title of CVE-1 (CVE-1) — shopware/core 6.7.8.0")
	assert.Contains(t, body, "recommended: 6.7.10.1")
	assert.Contains(t, body, "https://app.shopmon.test/app/advisories/CVE-1")
}

// A higher rating after the summary is news: the shop has to act now.
func TestAdvisoryThatTurnsUrgentAlertsAfterTheSummary(t *testing.T) {
	f := newAlertFixture(t)
	f.twig(t, "CVE-1", "high", f.shops[0])
	f.rematch(t)
	require.NoError(t, f.svc.SendSummary(context.Background()))
	mailertest.AssertEmailCount(t, f.mails, 1)

	f.exec(t, `UPDATE composer_advisory SET severity_override = 'critical'`)
	f.rematch(t)
	mailertest.AssertEmailCount(t, f.mails, 2)
	assert.Contains(t, f.lastMail(t), "New urgent advisories: 1.")
}

func TestSecurityPluginAndIgnoresStopAlerts(t *testing.T) {
	f := newAlertFixture(t)
	a, b := f.shops[0], f.shops[1]
	f.core(t, "CVE-FIXED", "critical", a)
	f.twig(t, "CVE-IGNORED", "critical", b)
	f.exec(t, `INSERT INTO security_plugin_fix (ghsa_id, plugin_branch, plugin_version, shopware_branch) VALUES ('GHSA-CVE-FIXED', '4', '4.0.9', '6.7')`)
	f.exec(t, `INSERT INTO security_plugin_coverage (plugin_branch, ghsa_count) VALUES ('4', 1)`)
	f.exec(t, `INSERT INTO environment_extension (environment_id, name, label, active, version, installed) VALUES ($1, 'SwagPlatformSecurity', 'Security', true, '4.0.9', true)`, a)
	f.exec(t, `UPDATE environment SET ignores = '["security.CVE-IGNORED"]' WHERE id = $1`, b)

	f.rematch(t)
	require.NoError(t, f.svc.SendSummary(context.Background()))
	mailertest.AssertEmailCount(t, f.mails, 0)

	// The store knows the plugin once its catalog is synced.
	f.exec(t, `DELETE FROM environment_extension`)
	f.exec(t, `INSERT INTO store_extension (name) VALUES ('SwagPlatformSecurity')`)
	f.exec(t, `INSERT INTO environment_store_extension (environment_id, extension_name, label, active, version, installed) VALUES ($1, 'SwagPlatformSecurity', 'Security', true, '4.0.9', true)`, a)
	f.rematch(t)
	mailertest.AssertEmailCount(t, f.mails, 0)

	// An older plugin does not have the fix.
	f.exec(t, `UPDATE environment_store_extension SET version = '4.0.8'`)
	f.rematch(t)
	mailertest.AssertEmailCount(t, f.mails, 1)
	assert.Contains(t, f.lastMail(t), "CVE-FIXED")
}

// The setting for every advisory right away is off until this very event is
// switched on, and the summary still lists them.
func TestRoutineAdvisoriesRightAwayAreOptIn(t *testing.T) {
	f := newAlertFixture(t)
	f.prefer(t, "", "email", true)
	f.twig(t, "CVE-1", "low", f.shops[0])
	f.rematch(t)
	mailertest.AssertEmailCount(t, f.mails, 0)

	f.prefer(t, "advisory_routine", "email", true)
	f.twig(t, "CVE-2", "low", f.shops[0])
	f.rematch(t)
	f.rematch(t)
	mailertest.AssertEmailCount(t, f.mails, 1)
	body := f.lastMail(t)
	assert.Contains(t, body, "CVE-2")
	assert.NotContains(t, body, "CVE-1")
	assert.Empty(t, f.inbox(t), "only email was switched on")

	require.NoError(t, f.svc.SendSummary(context.Background()))
	assert.Contains(t, f.lastMail(t), "Advisories: 2")
}

// People only hear about the shops they watch.
func TestAlertOnlyCoversWatchedShops(t *testing.T) {
	f := newAlertFixture(t)
	f.exec(t, `DELETE FROM notification_preference WHERE scope_id = $1`, strconv.Itoa(int(f.shops[1])))
	f.core(t, "CVE-BOTH", "critical", f.shops[0], f.shops[1])
	f.core(t, "CVE-BETA", "critical", f.shops[1])
	// The package is shared, so move the first shop out of the second range.
	f.exec(t, `UPDATE composer_advisory_package SET affected_versions = '>=6.6.0.0,<6.7.0.0' WHERE advisory_id = 'CVE-BETA'`)
	f.exec(t, `UPDATE environment_sbom_component SET version = '6.6.1.0' WHERE environment_id = $1`, f.shops[1])
	f.exec(t, `UPDATE composer_advisory_package SET affected_versions = '>=6.6.0.0,<6.7.10.1' WHERE advisory_id = 'CVE-BOTH'`)
	f.rematch(t)

	mailertest.AssertEmailCount(t, f.mails, 1)
	body := f.lastMail(t)
	assert.Contains(t, body, "CVE-BOTH")
	assert.NotContains(t, body, "CVE-BETA")
	assert.NotContains(t, body, "Beta")
}

func TestLongAlertsCountTheRest(t *testing.T) {
	f := newAlertFixture(t)
	for i := range maxNotifiedLines + 2 {
		f.core(t, fmt.Sprintf("CVE-%02d", i), "critical", f.shops[0])
	}
	f.rematch(t)
	assert.Contains(t, f.lastMail(t), "2 more, see the details")
}

// Shared channels don't depend on anyone watching. Each gets the shops it
// covers, and a failure elsewhere is retried without posting to them again.
func TestDestinationsGetTheirShopsOnce(t *testing.T) {
	f := newAlertFixture(t)
	ctx := context.Background()
	var betaShop int32
	require.NoError(t, f.Pool.QueryRow(ctx, `SELECT shop_id FROM environment WHERE id = $1`, f.shops[1]).Scan(&betaShop))
	for id, shopID := range map[string]int32{"org": 0, "shop": betaShop} {
		dsn, err := crypto.Encrypt("slack://default?webhook_url=https%3A%2F%2Fhooks.slack.com%2Fservices%2F"+id, f.Cfg.AppSecret)
		require.NoError(t, err)
		_, err = f.Queries.CreateNotificationDestination(ctx, queries.CreateNotificationDestinationParams{ID: id, Name: id, OrganizationID: "org-1", ShopID: shopID, Dsn: dsn})
		require.NoError(t, err)
	}
	f.core(t, "CVE-1", "high", f.shops[0], f.shops[1])

	f.svc.queries = queries.New(failingDB{f.Pool, "GetEnvironmentNotificationSubscribers"})
	_, err := f.svc.rematchEnvironments(ctx)
	require.ErrorIs(t, err, assert.AnError)
	require.Len(t, f.poster.Posts, 2)
	assert.Empty(t, f.NotifiedAdvisories(t, f.shops[0]), "nobody watching was told yet")

	f.svc.queries = f.Queries
	f.rematch(t)
	require.Len(t, f.poster.Posts, 2)
	mailertest.AssertEmailCount(t, f.mails, 1)
	assert.Equal(t, []string{"CVE-1"}, f.NotifiedAdvisories(t, f.shops[0]))

	for _, post := range f.poster.Posts {
		assert.Contains(t, post.Text, "Beta · Production")
		if strings.HasSuffix(post.DSN, "shop") {
			assert.NotContains(t, post.Text, "Alpha")
		} else {
			assert.Contains(t, post.Text, "Alpha · Production")
		}
	}
}

// One broken webhook must not repeat an alert for everybody else when the next
// advisory comes.
func TestFailedDestinationDoesNotRepeatAlerts(t *testing.T) {
	f := newAlertFixture(t)
	ctx := context.Background()
	_, err := f.Queries.CreateNotificationDestination(ctx, queries.CreateNotificationDestinationParams{ID: "broken", Name: "broken", OrganizationID: "org-1", Dsn: "not encrypted"})
	require.NoError(t, err)

	f.core(t, "CVE-1", "high", f.shops[0])
	_, err = f.svc.rematchEnvironments(ctx)
	require.Error(t, err)
	f.core(t, "CVE-2", "high", f.shops[0])
	_, err = f.svc.rematchEnvironments(ctx)
	require.Error(t, err)
	mailertest.AssertEmailCount(t, f.mails, 2)
	assert.Contains(t, f.lastMail(t), "CVE-2")
	assert.NotContains(t, f.lastMail(t), "CVE-1")
	assert.Empty(t, f.NotifiedAdvisories(t, f.shops[0]))

	f.exec(t, `DELETE FROM notification_destination`)
	f.rematch(t)
	mailertest.AssertEmailCount(t, f.mails, 2)
	assert.Equal(t, []string{"CVE-1", "CVE-2"}, f.NotifiedAdvisories(t, f.shops[0]))
	var left int
	require.NoError(t, f.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM environment_advisory_delivery`).Scan(&left))
	assert.Zero(t, left)
}

// Somebody who asked for every advisory must not miss one because their
// settings could not be read.
func TestUnreadablePreferencesAreRetried(t *testing.T) {
	f := newAlertFixture(t)
	f.prefer(t, "advisory_routine", "email", true)
	f.twig(t, "CVE-1", "low", f.shops[0])
	working := f.svc.notifier
	sender, err := mail.NewServiceWithTransport(f.mails, "noreply@shopmon.test", "", "https://app.shopmon.test")
	require.NoError(t, err)
	f.svc.notifier = notify.NewDispatcher(queries.New(failingDB{f.Pool, "ListNotificationPreferences"}), sender, notify.DestinationConfig{})
	_, err = f.svc.rematchEnvironments(context.Background())
	require.Error(t, err)
	mailertest.AssertEmailCount(t, f.mails, 0)

	f.svc.notifier = working
	f.rematch(t)
	mailertest.AssertEmailCount(t, f.mails, 1)
}

// Each shop is listed with the package it has, and a library that the same
// urgent advisory affects belongs into the alert too.
func TestAlertNamesThePackagesOfEachShop(t *testing.T) {
	f := newAlertFixture(t)
	a, b := f.shops[0], f.shops[1]
	f.core(t, "CVE-1", "high", a)
	for pkg, shop := range map[string]int32{"shopware/storefront": b, "acme/library": a} {
		f.exec(t, `INSERT INTO composer_advisory_package (advisory_id, package_name, affected_versions) VALUES ('CVE-1', $1, '<6.7.10.1')`, pkg)
		f.exec(t, `INSERT INTO environment_sbom_component (environment_id, package_name, version) VALUES ($1, $2, '6.7.8.0')`, shop, pkg)
	}
	f.rematch(t)
	body := f.lastMail(t)
	assert.Contains(t, body, "New urgent advisories: 1.")
	assert.Regexp(t, `shopware/core in Alpha · Production\s*[<\r\n]`, body)
	assert.Regexp(t, `shopware/storefront in Beta · Production\s*[<\r\n]`, body)
	assert.Regexp(t, `acme/library in Alpha · Production\s*[<\r\n]`, body)
}

// GitHub's fixed version does not have to fix every package.
func TestSummaryOnlyNamesVersionsThatFixEverything(t *testing.T) {
	f := newAlertFixture(t)
	f.core(t, "CVE-1", "medium", f.shops[0])
	f.exec(t, `UPDATE composer_advisory_package SET affected_versions = '<6.7.10.2'`)
	f.rematch(t)
	require.NoError(t, f.svc.SendSummary(context.Background()))
	assert.Contains(t, f.lastMail(t), "Update Shopware 6.7 to a fixed version.")
}

func TestSummaryNamesTheShopwareUpdateThatBringsSymfony(t *testing.T) {
	f := newAlertFixture(t)
	f.match(t, "CVE-1", "high", "symfony/mime", "v7.2.1", ">=7.2.0,<7.3.4", f.shops[0])
	f.rematch(t)
	require.NoError(t, f.svc.SendSummary(context.Background()))
	assert.Contains(t, f.lastMail(t), "Update to a Shopware release that comes with a fixed Symfony.")
}

// unfoldQuotedPrintable strips MIME quoted-printable soft line breaks so
// assertions can match readable phrases in a captured raw message.
func unfoldQuotedPrintable(raw []byte) string {
	s := strings.ReplaceAll(string(raw), "=\r\n", "")
	s = strings.ReplaceAll(s, "=\n", "")
	return strings.NewReplacer("=C2=B7", "·", "=E2=80=94", "—").Replace(s)
}

// failingDB fails one named query.
type failingDB struct {
	queries.DBTX
	name string
}

func (db failingDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "-- name: "+db.name+" ") {
		return nil, assert.AnError
	}
	return db.DBTX.Query(ctx, sql, args...)
}
