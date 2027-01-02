package scrape

import (
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shyim/go-mailer/mailertest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	catalogsync "github.com/friendsofshopware/shopmon/api/internal/catalog/sync"
	"github.com/friendsofshopware/shopmon/api/internal/config"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/mail"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
)

// redCheckRun persists scrapes with the given checks one after the other and
// sends what they notify about.
type redCheckRun struct {
	t       *testing.T
	h       *Service
	pool    *pgxpool.Pool
	env     queries.GetAllEnvironmentsRow
	mails   *mailertest.RecordingTransport
	ignores []string
}

func newRedCheckRun(t *testing.T) *redCheckRun {
	t.Helper()
	env := testutil.SetupDB(t)
	env.SeedUser(t, "watcher", "Watcher", "watcher@example.com", "user")
	env.SeedOrganization(t, "org-1", "Org One", "org-one", "watcher")
	id := int32(env.SeedEnvironment(t, "org-1", env.SeedShop(t, "org-1", "Alpha"), "Production", "https://example.com"))
	_, err := env.Pool.Exec(t.Context(), `INSERT INTO notification_preference (user_id, scope_type, scope_id, event_type, channel, enabled)
		VALUES ('watcher', 'environment', $1, '', '', true)`, strconv.Itoa(int(id)))
	require.NoError(t, err)
	seedStoreCatalog(t, env.Pool)
	cfg := &config.Config{}
	h := NewService(env.Pool, env.Queries, cfg, nil, catalogsync.NewService(env.Pool, env.Queries, cfg), nil)
	recorder := mailertest.NewRecordingTransport("")
	sender, err := mail.NewServiceWithTransport(recorder, "noreply@shopmon.test", "", "https://app.shopmon.test")
	require.NoError(t, err)
	t.Cleanup(func() { _ = sender.Close() })
	h.notifier = notify.NewDispatcher(h.queries, sender, notify.DestinationConfig{})
	return &redCheckRun{t: t, h: h, pool: env.Pool, env: reloadEnv(t, h, id), mails: recorder}
}

// scrape returns the transition and how many emails it sent.
func (r *redCheckRun) scrape(checks ...checker.Check) (*statusTransition, int) {
	r.t.Helper()
	old, err := r.h.queries.GetEnvironmentChecks(r.t.Context(), r.env.ID)
	require.NoError(r.t, err)
	return r.scrapeWith(&statusDecision{oldChecks: old, ignores: r.ignores}, checks...)
}

func (r *redCheckRun) scrapeWith(d *statusDecision, checks ...checker.Check) (*statusTransition, int) {
	r.t.Helper()
	before := len(r.mails.Messages())
	res := baseScrapeResult()
	res.checks = checks
	res.decision = d
	require.NoError(r.t, r.h.persistScrapeResult(r.t.Context(), r.env, res))
	if d.transition != nil && !d.transition.silent {
		r.h.dispatchStatusTransition(r.t.Context(), r.env, d.transition)
	}
	return d.transition, len(r.mails.Messages()) - before
}

func red(id string) checker.Check {
	return checker.Check{ID: id, Level: checker.StatusRed, MessageKey: "check." + id, Source: checker.SourceFroshTools}
}

func TestNewRedCheckAlertsWhileRed(t *testing.T) {
	r := newRedCheckRun(t)

	_, sent := r.scrape(red("frosh.a"))
	assert.Equal(t, 1, sent, "the status change")

	tr, sent := r.scrape(red("frosh.a"))
	assert.Nil(t, tr, "nothing new")
	assert.Zero(t, sent)

	tr, sent = r.scrape(red("frosh.a"), red("frosh.b"), red("frosh.c"))
	require.NotNil(t, tr)
	assert.Equal(t, 1, sent, "one message for both, even within an hour of the status change")
	body := string(r.mails.Messages()[1].Bytes())
	assert.Contains(t, body, "check.frosh.b")
	assert.Contains(t, body, "check.frosh.c")
	assert.NotContains(t, body, "check.frosh.a")

	events, err := r.h.queries.ListEnvironmentStatusEvents(t.Context(), r.env.ID)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "red", events[0].OldStatus)
	assert.Equal(t, "red", events[0].NewStatus)
	assert.Contains(t, string(events[0].Reasons), "check.frosh.b")

	rows, err := r.h.queries.ListNotifications(t.Context(), "watcher")
	require.NoError(t, err)
	require.Len(t, rows, 2, "the inbox keeps the status change next to the new problems")
	messages := []string{rows[0].Message, rows[1].Message}
	assert.Contains(t, messages, "The environment was already red. Other red checks still open: 1")
}

func TestReplacedRedCheckAlerts(t *testing.T) {
	r := newRedCheckRun(t)
	r.scrape(red("frosh.a"))
	_, sent := r.scrape(red("frosh.b"))
	require.Equal(t, 1, sent)
	assert.Contains(t, string(r.mails.Messages()[1].Bytes()), "No other red checks are open")
}

func TestRedCheckIsAnnouncedOncePerDay(t *testing.T) {
	r := newRedCheckRun(t)
	r.scrape(red("frosh.a"), red("frosh.b"))

	// b was announced by the status change.
	r.scrape(red("frosh.a"))
	tr, sent := r.scrape(red("frosh.a"), red("frosh.b"))
	assert.Nil(t, tr)
	assert.Zero(t, sent)

	r.scrape(red("frosh.a"))
	_, err := r.pool.Exec(t.Context(), `UPDATE lock SET expires = NOW() - INTERVAL '1 second'`)
	require.NoError(t, err)
	_, sent = r.scrape(red("frosh.a"), red("frosh.b"))
	assert.Equal(t, 1, sent, "a day later it is news again")
}

func TestQuietCasesWhileRed(t *testing.T) {
	r := newRedCheckRun(t)
	r.ignores = []string{"frosh.ignored"}
	r.scrape(red("frosh.a"))

	yellow := red("frosh.y")
	yellow.Level = checker.StatusYellow
	tr, sent := r.scrape(red("frosh.a"), red("frosh.ignored"), yellow)
	assert.Nil(t, tr, "ignored and yellow checks")
	assert.Zero(t, sent)
}

func TestChecksWithTheirOwnAlertOnlyGoOnTheTimeline(t *testing.T) {
	r := newRedCheckRun(t)
	r.scrape(red("frosh.a"))
	_, err := r.pool.Exec(t.Context(), `INSERT INTO composer_advisory (advisory_id, title) VALUES ('ADV-1', 'x')`)
	require.NoError(t, err)
	_, err = r.pool.Exec(t.Context(), `INSERT INTO environment_advisory_match (environment_id, advisory_id, package_name, installed_version, affected_versions)
		VALUES ($1, 'ADV-1', 'twig/twig', '1.0', '<2')`, r.env.ID)
	require.NoError(t, err)

	account := red("account.x")
	account.Source = checker.SourceAccounts
	matched := red("security.1")
	matched.Source, matched.MessageParams = checker.SourceSecurity, map[string]any{"id": "ADV-1"}

	tr, sent := r.scrape(red("frosh.a"), account, matched)
	require.NotNil(t, tr)
	assert.Len(t, tr.reasons, 2)
	assert.Zero(t, sent)

	// A shop without a package list gets no advisory alert, so this one counts.
	unmatched := red("security.2")
	unmatched.Source, unmatched.MessageParams = checker.SourceSecurity, map[string]any{"id": "ADV-2"}
	_, sent = r.scrape(red("frosh.a"), account, matched, unmatched)
	assert.Equal(t, 1, sent)
}

func TestTurningRedSoonAfterYellowStillEmails(t *testing.T) {
	r := newRedCheckRun(t)
	yellow := red("frosh.a")
	yellow.Level = checker.StatusYellow

	_, sent := r.scrape(yellow)
	assert.Equal(t, 1, sent)
	_, sent = r.scrape(red("frosh.a"))
	assert.Equal(t, 1, sent, "red within an hour of yellow")

	rows, err := r.h.queries.ListNotifications(t.Context(), "watcher")
	require.NoError(t, err)
	assert.Len(t, rows, 1, "the inbox still has one status entry")
}

func TestNewRedCheckIsComparedWithTheStoredChecks(t *testing.T) {
	r := newRedCheckRun(t)
	r.scrape(red("frosh.a"))

	// This scrape read its checks before another one stored that b is fine.
	stale := []queries.EnvironmentCheck{oldCheck("frosh.a", "red"), oldCheck("frosh.b", "red")}
	_, sent := r.scrapeWith(&statusDecision{oldChecks: stale}, red("frosh.a"), red("frosh.b"))
	assert.Equal(t, 1, sent)

	// Reading them failed: a and b are still known, c is new.
	tr, sent := r.scrapeWith(&statusDecision{}, red("frosh.a"), red("frosh.b"), red("frosh.c"))
	require.NotNil(t, tr)
	assert.Len(t, tr.reasons, 1)
	assert.Equal(t, 1, sent)
}

func TestStatusChangeRestartsTheQuietPeriod(t *testing.T) {
	r := newRedCheckRun(t)
	key := redCheckLockKey(r.env.ID, "frosh.b")
	require.NoError(t, r.h.queries.AcquireLock(t.Context(), queries.AcquireLockParams{
		Key: key, Expires: pgtype.Timestamp{Time: time.Now().UTC().Add(time.Hour), Valid: true},
	}))
	_, sent := r.scrape(red("frosh.b"))
	require.Equal(t, 1, sent)

	var hours float64
	require.NoError(t, r.pool.QueryRow(t.Context(), `SELECT EXTRACT(EPOCH FROM expires - NOW()::timestamp)::float8 / 3600 FROM lock WHERE key = $1`, key).Scan(&hours))
	assert.Greater(t, hours, 20.0)
}

func TestHeldBackStatusAlertDoesNotSilenceTheCheck(t *testing.T) {
	r := newRedCheckRun(t)
	r.scrape(red("frosh.a"))
	r.scrape()
	_, sent := r.scrape(red("frosh.b"))
	require.Zero(t, sent, "a second red status within the hour")

	r.scrape(red("frosh.c"))
	_, sent = r.scrape(red("frosh.c"), red("frosh.b"))
	assert.Equal(t, 1, sent, "the first message that names b")
}
