package scrape

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/mail"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
	"github.com/shyim/go-mailer/mailertest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func oldCheck(id, level string) queries.EnvironmentCheck {
	key := "check." + id
	return queries.EnvironmentCheck{CheckID: id, Level: level, MessageKey: &key}
}

func newCheck(id, level string) checker.Check {
	return checker.Check{ID: id, Level: checker.Status(level), MessageKey: "check." + id}
}

func TestNotifyCertificateExpiry(t *testing.T) {
	for _, status := range []string{"green", "yellow", "red"} {
		t.Run(status, func(t *testing.T) {
			h, pool, env := setupPersistTest(t)
			ctx := t.Context()
			_, err := pool.Exec(ctx, `UPDATE environment SET status = $1 WHERE id = $2`, status, env.ID)
			require.NoError(t, err)
			subscribe(t, pool, env.ID)
			recorder := mailertest.NewRecordingTransport("")
			sender, err := mail.NewServiceWithTransport(recorder, "noreply@shopmon.test", "", "https://app.shopmon.test")
			require.NoError(t, err)
			t.Cleanup(func() { _ = sender.Close() })
			h.notifier = notify.NewDispatcher(h.queries, sender, notify.DestinationConfig{})
			expiresAt := time.Now().Add(6 * 24 * time.Hour).UTC().Format(time.RFC3339)
			checks := []checker.Check{{ID: "https.certificate_expiry", Level: checker.StatusYellow, MessageKey: "check.https.certificateExpiring", MessageParams: map[string]any{"expiresAt": expiresAt}, Source: checker.SourceSecurity}}
			h.notifyCertificateExpiry(ctx, env, checks, nil)
			messages := recorder.Messages()
			require.Len(t, messages, 1, "certificate expiry alerts regardless of overall status")
			assert.Contains(t, string(messages[0].Bytes()), "certificate")
			rows, err := h.queries.ListNotifications(ctx, "watcher")
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Equal(t, "warning", rows[0].Level)
			assert.Equal(t, "notification.certificateExpiring.message", *rows[0].MessageKey)
			assert.Contains(t, rows[0].Message, expiresAt)
			require.NoError(t, h.queries.MarkAllNotificationsRead(ctx, "watcher"))
			h.notifyCertificateExpiry(ctx, env, checks, nil)
			assert.Len(t, recorder.Messages(), 1, "repeated scrapes are deduped")
			rows, err = h.queries.ListNotifications(ctx, "watcher")
			require.NoError(t, err)
			assert.True(t, rows[0].Read, "deduped scrapes do not reset read notifications")

			_, err = pool.Exec(ctx, `UPDATE lock SET expires = NOW() - INTERVAL '1 second'`)
			require.NoError(t, err)
			h.notifyCertificateExpiry(ctx, env, checks, nil)
			assert.Len(t, recorder.Messages(), 2, "unrenewed certificates receive a daily reminder")

			checks[0].MessageParams["expiresAt"] = time.Now().Add(5 * 24 * time.Hour).UTC().Format(time.RFC3339)
			h.notifyCertificateExpiry(ctx, env, checks, nil)
			assert.Len(t, recorder.Messages(), 3, "a different certificate expiry has its own dedup key")
		})
	}
}

func TestNotifyCertificateExpirySkipsNonWarningsAndIgnores(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	subscribe(t, pool, env.ID)
	ctx := t.Context()
	warning := checker.Check{ID: "https.certificate_expiry", Level: checker.StatusYellow, MessageParams: map[string]any{"expiresAt": "2027-01-01T00:00:00Z"}}
	h.notifyCertificateExpiry(ctx, env, nil, nil)
	h.notifyCertificateExpiry(ctx, env, []checker.Check{warning}, []string{warning.ID})
	valid := warning
	valid.Level = checker.StatusGreen
	h.notifyCertificateExpiry(ctx, env, []checker.Check{valid}, nil)
	rows, err := h.queries.ListNotifications(ctx, "watcher")
	require.NoError(t, err)
	assert.Empty(t, rows)
}

func TestNotifyCertificateExpiryRetriesFailedDelivery(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx := t.Context()
	subscribe(t, pool, env.ID)
	h.notifier = notify.NewDispatcher(h.queries, failingMailer{err: errors.New("smtp unavailable")}, notify.DestinationConfig{})
	expiresAt := "2027-01-01T00:00:00Z"
	checks := []checker.Check{{ID: "https.certificate_expiry", Level: checker.StatusYellow, MessageParams: map[string]any{"expiresAt": expiresAt}}}
	key := fmt.Sprintf("environment.certificate-expiring.%d.%s.delivered", env.ID, expiresAt)
	h.notifyCertificateExpiry(ctx, env, checks, nil)
	held, err := h.queries.IsLocked(ctx, key)
	require.NoError(t, err)
	assert.False(t, held, "partial delivery must not consume the alert")

	recorder := mailertest.NewRecordingTransport("")
	sender, err := mail.NewServiceWithTransport(recorder, "noreply@shopmon.test", "", "https://app.shopmon.test")
	require.NoError(t, err)
	t.Cleanup(func() { _ = sender.Close() })
	h.notifier = notify.NewDispatcher(h.queries, sender, notify.DestinationConfig{})
	h.notifyCertificateExpiry(ctx, env, checks, nil)
	assert.Len(t, recorder.Messages(), 1)
	held, err = h.queries.IsLocked(ctx, key)
	require.NoError(t, err)
	assert.True(t, held)
}

type pendingCertificateMailer struct {
	failingMailer
	started chan struct{}
	finish  chan struct{}
}

func (m pendingCertificateMailer) Send(ctx context.Context, _ string, _ mail.Email) error {
	close(m.started)
	select {
	case <-m.finish:
		return m.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestNotifyCertificateExpiryOverlappingFailureRemainsRetryable(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	subscribe(t, pool, env.ID)
	mailer := pendingCertificateMailer{failingMailer: failingMailer{err: errors.New("smtp unavailable")}, started: make(chan struct{}), finish: make(chan struct{})}
	h.notifier = notify.NewDispatcher(h.queries, mailer, notify.DestinationConfig{})
	checks := []checker.Check{{ID: "https.certificate_expiry", Level: checker.StatusYellow, MessageParams: map[string]any{"expiresAt": "2027-01-01T00:00:00Z"}}}
	key := fmt.Sprintf("environment.certificate-expiring.%d.2027-01-01T00:00:00Z.delivered", env.ID)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.notifyCertificateExpiry(ctx, env, checks, nil)
	}()
	select {
	case <-mailer.started:
	case <-ctx.Done():
		t.Fatal("first email attempt did not start")
	}
	h.notifyCertificateExpiry(ctx, env, checks, nil)
	held, err := h.queries.IsLocked(ctx, key)
	require.NoError(t, err)
	assert.False(t, held, "an overlapping scrape must not mark an in-progress email delivered")
	close(mailer.finish)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("first email attempt did not finish")
	}
	held, err = h.queries.IsLocked(ctx, key)
	require.NoError(t, err)
	assert.False(t, held, "a failed email must remain retryable")
	recorder := mailertest.NewRecordingTransport("")
	sender, err := mail.NewServiceWithTransport(recorder, "noreply@shopmon.test", "", "https://app.shopmon.test")
	require.NoError(t, err)
	t.Cleanup(func() { _ = sender.Close() })
	h.notifier = notify.NewDispatcher(h.queries, sender, notify.DestinationConfig{})
	h.notifyCertificateExpiry(ctx, env, checks, nil)
	assert.Len(t, recorder.Messages(), 1, "the next scrape retries the failed email")
	held, err = h.queries.IsLocked(ctx, key)
	require.NoError(t, err)
	assert.True(t, held)
}

func TestNotifyCertificateExpiryFailedEmailCleanupRemainsRetryable(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx := t.Context()
	subscribe(t, pool, env.ID)
	t.Cleanup(func() {
		_, err := pool.Exec(context.WithoutCancel(ctx), `DROP TRIGGER IF EXISTS reject_email_lock_delete ON lock; DROP FUNCTION IF EXISTS reject_email_lock_delete();`)
		assert.NoError(t, err)
	})
	_, err := pool.Exec(ctx, `
		DROP TRIGGER IF EXISTS reject_email_lock_delete ON lock;
		CREATE OR REPLACE FUNCTION reject_email_lock_delete() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'email lock cleanup unavailable'; END $$;
		CREATE TRIGGER reject_email_lock_delete BEFORE DELETE ON lock
		FOR EACH ROW WHEN (OLD.key LIKE 'alert_%') EXECUTE FUNCTION reject_email_lock_delete();`)
	require.NoError(t, err)
	h.notifier = notify.NewDispatcher(h.queries, failingMailer{err: errors.New("smtp unavailable")}, notify.DestinationConfig{})
	checks := []checker.Check{{ID: "https.certificate_expiry", Level: checker.StatusYellow, MessageParams: map[string]any{"expiresAt": "2027-01-01T00:00:00Z"}}}
	key := fmt.Sprintf("environment.certificate-expiring.%d.2027-01-01T00:00:00Z", env.ID)
	h.notifyCertificateExpiry(ctx, env, checks, nil)
	held, err := h.queries.IsLocked(ctx, "alert_"+key)
	require.NoError(t, err)
	assert.True(t, held, "the failed cleanup leaves the attempt lock held")
	h.notifyCertificateExpiry(ctx, env, checks, nil)
	held, err = h.queries.IsLocked(ctx, key+".delivered")
	require.NoError(t, err)
	assert.False(t, held, "a stale attempt must not become a delivered marker")
	var remaining float64
	require.NoError(t, pool.QueryRow(ctx, `SELECT EXTRACT(EPOCH FROM (expires - CURRENT_TIMESTAMP::timestamp))::float8 FROM lock WHERE key = $1`, "alert_"+key).Scan(&remaining))
	assert.LessOrEqual(t, remaining, time.Minute.Seconds(), "failed cleanup must not suppress email for 24 hours")
	_, err = pool.Exec(ctx, `UPDATE lock SET expires = NOW() - INTERVAL '1 second' WHERE key = $1`, "alert_"+key)
	require.NoError(t, err)
	recorder := mailertest.NewRecordingTransport("")
	sender, err := mail.NewServiceWithTransport(recorder, "noreply@shopmon.test", "", "https://app.shopmon.test")
	require.NoError(t, err)
	t.Cleanup(func() { _ = sender.Close() })
	h.notifier = notify.NewDispatcher(h.queries, sender, notify.DestinationConfig{})
	h.notifyCertificateExpiry(ctx, env, checks, nil)
	assert.Len(t, recorder.Messages(), 1, "a stale lock's expiry allows email retry even if cleanup is still broken")
	held, err = h.queries.IsLocked(ctx, key+".delivered")
	require.NoError(t, err)
	assert.True(t, held)
}

func TestNotifyCertificateExpiryWaitsForRecipients(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx := t.Context()
	checks := []checker.Check{{ID: "https.certificate_expiry", Level: checker.StatusYellow, MessageParams: map[string]any{"expiresAt": "2027-01-01T00:00:00Z"}}}
	h.notifyCertificateExpiry(ctx, env, checks, nil)
	subscribe(t, pool, env.ID)
	h.notifyCertificateExpiry(ctx, env, checks, nil)
	rows, err := h.queries.ListNotifications(ctx, "watcher")
	require.NoError(t, err)
	assert.Len(t, rows, 1, "no recipients must not consume the alert")
}

func TestComputeStatusReasonsDegraded(t *testing.T) {
	old := []queries.EnvironmentCheck{
		oldCheck("a", "green"),
		oldCheck("b", "green"),
	}
	// b worsened to red, c appeared as yellow, a stayed green.
	now := []checker.Check{
		newCheck("a", "green"),
		newCheck("b", "red"),
		newCheck("c", "yellow"),
	}

	reasons := computeStatusReasons(old, now, true)
	if len(reasons) != 2 {
		t.Fatalf("expected 2 degradation reasons, got %d: %+v", len(reasons), reasons)
	}
	got := map[string]string{}
	for _, r := range reasons {
		got[r.Key] = r.Level
	}
	if got["check.b"] != "red" || got["check.c"] != "yellow" {
		t.Fatalf("unexpected reasons: %+v", got)
	}
}

func TestComputeStatusReasonsRecovered(t *testing.T) {
	old := []queries.EnvironmentCheck{
		oldCheck("a", "red"),
		oldCheck("b", "yellow"),
		oldCheck("c", "green"),
	}
	// a recovered to green, b disappeared (implicitly green), c stayed green.
	now := []checker.Check{
		newCheck("a", "green"),
		newCheck("c", "green"),
	}

	reasons := computeStatusReasons(old, now, false)
	if len(reasons) != 2 {
		t.Fatalf("expected 2 recovery reasons, got %d: %+v", len(reasons), reasons)
	}
	got := map[string]bool{}
	for _, r := range reasons {
		got[r.Key] = true
	}
	if !got["check.a"] || !got["check.b"] {
		t.Fatalf("expected a and b as recovered reasons, got %+v", got)
	}
}

func TestComputeStatusReasonsNoChange(t *testing.T) {
	old := []queries.EnvironmentCheck{oldCheck("a", "red")}
	now := []checker.Check{newCheck("a", "red")}

	if reasons := computeStatusReasons(old, now, true); len(reasons) != 0 {
		t.Fatalf("expected no degradation reasons when nothing worsened, got %+v", reasons)
	}
	if reasons := computeStatusReasons(old, now, false); len(reasons) != 0 {
		t.Fatalf("expected no recovery reasons when nothing improved, got %+v", reasons)
	}
}

var froshUnavailable = checker.UnavailableSource{Source: checker.SourceFroshTools, IDPrefix: "frosh."}

func sourcedCheck(id, level, source string) queries.EnvironmentCheck {
	c := oldCheck(id, level)
	c.Source = source
	c.Params = []byte(`{"snippet":"` + id + `"}`)
	return c
}

func TestCarryOverChecksKeepsUnavailableHTTPS(t *testing.T) {
	old := []queries.EnvironmentCheck{
		sourcedCheck("https.post_quantum", "yellow", checker.SourceSecurity),
		sourcedCheck("security.CVE-2026-1", "red", checker.SourceSecurity),
	}
	unavailable := []checker.UnavailableSource{{Source: checker.SourceSecurity, IDPrefix: "https."}}
	carried := carryOverChecks(old, nil, unavailable)
	if len(carried) != 1 || carried[0].ID != "https.post_quantum" {
		t.Fatalf("expected only the unavailable HTTPS check carried over, got %+v", carried)
	}
	if status := checker.AggregateStatus(carried, nil); status != checker.StatusYellow {
		t.Fatalf("expected HTTPS warning to remain while probe is unavailable, got %q", status)
	}
}

func TestCarryOverChecksKeepsUnavailableSourceFindings(t *testing.T) {
	old := []queries.EnvironmentCheck{
		sourcedCheck("frosh.elasticsearch", "red", checker.SourceFroshTools),
		sourcedCheck("frosh.phpGood", "green", checker.SourceFroshTools),
		sourcedCheck("shopware.env", "yellow", checker.SourceShopware),
	}
	// The Shopware checks were re-evaluated; FroshTools timed out.
	now := []checker.Check{newCheck("shopware.env", "green")}

	carried := carryOverChecks(old, now, []checker.UnavailableSource{froshUnavailable})
	if len(carried) != 2 {
		t.Fatalf("expected both FroshTools checks carried over, got %d: %+v", len(carried), carried)
	}

	byID := map[string]checker.Check{}
	for _, c := range carried {
		byID[c.ID] = c
	}
	es, ok := byID["frosh.elasticsearch"]
	if !ok {
		t.Fatalf("expected frosh.elasticsearch to be carried over, got %+v", byID)
	}
	if es.Level != checker.StatusRed {
		t.Fatalf("expected the carried check to keep its red level, got %q", es.Level)
	}
	if es.MessageKey != "check.frosh.elasticsearch" || es.Source != checker.SourceFroshTools {
		t.Fatalf("expected key/source preserved, got %+v", es)
	}
	if es.MessageParams["snippet"] != "frosh.elasticsearch" {
		t.Fatalf("expected params preserved, got %+v", es.MessageParams)
	}
	if _, ok := byID["shopware.env"]; ok {
		t.Fatalf("checks of available sources must not be carried over: %+v", byID)
	}

	// The environment must stay red instead of reporting a false recovery.
	if status := checker.AggregateStatus(append(now, carried...), nil); status != checker.StatusRed {
		t.Fatalf("expected status to stay red while FroshTools is unreachable, got %q", status)
	}
}

func TestCarryOverChecksSkipsRereportedChecks(t *testing.T) {
	old := []queries.EnvironmentCheck{
		sourcedCheck("frosh.phpGood", "red", checker.SourceFroshTools),
		sourcedCheck("frosh.cacheWarning", "yellow", checker.SourceFroshTools),
	}
	// Health responded (phpGood now green), performance did not.
	now := []checker.Check{newCheck("frosh.phpGood", "green")}

	carried := carryOverChecks(old, now, []checker.UnavailableSource{froshUnavailable})
	if len(carried) != 1 || carried[0].ID != "frosh.cacheWarning" {
		t.Fatalf("expected only the unreported check carried over, got %+v", carried)
	}
}

func TestCarryOverChecksWithoutUnavailableSources(t *testing.T) {
	old := []queries.EnvironmentCheck{sourcedCheck("frosh.phpGood", "red", checker.SourceFroshTools)}

	if carried := carryOverChecks(old, nil, nil); len(carried) != 0 {
		t.Fatalf("expected nothing carried over when every source was evaluated, got %+v", carried)
	}
}

// Several checkers report under SourceShopware. When only one of them loses its
// data, the others were still evaluated, so their vanished findings are real
// resolutions and must not be resurrected.
func TestCarryOverChecksDoesNotCrossDatasets(t *testing.T) {
	old := []queries.EnvironmentCheck{
		sourcedCheck("task.product_export", "yellow", checker.SourceShopware),
		sourcedCheck("shopware.env", "yellow", checker.SourceShopware),
		sourcedCheck("admin.worker", "yellow", checker.SourceShopware),
	}
	// The cache info fetch failed, so only shopware.env is unknown. The task
	// checker ran and reported everything on schedule; the worker checker ran
	// and reported the admin worker disabled.
	now := []checker.Check{newCheck("task.all", "green"), newCheck("admin.worker", "green")}
	unavailable := []checker.UnavailableSource{{Source: checker.SourceShopware, IDPrefix: "shopware.env"}}

	carried := carryOverChecks(old, now, unavailable)
	if len(carried) != 1 || carried[0].ID != "shopware.env" {
		t.Fatalf("expected only the unevaluated environment check carried over, got %+v", carried)
	}

	// The resolved task and worker findings must not hold the status at yellow.
	if status := checker.AggregateStatus(append(now, carried...), nil); status != checker.StatusYellow {
		t.Fatalf("expected yellow from the carried environment check alone, got %q", status)
	}
	if status := checker.AggregateStatus(now, nil); status != checker.StatusGreen {
		t.Fatalf("sanity: the evaluated checks alone should be green, got %q", status)
	}
}

func TestCarryOverChecksFallsBackToRenderedMessage(t *testing.T) {
	// A row written before checks moved to translation keys: message_key is NULL
	// and only the rendered English text survives.
	legacy := sourcedCheck("frosh.elasticsearch", "red", checker.SourceFroshTools)
	legacy.MessageKey = nil
	legacy.Message = "Elasticsearch is not reachable"

	carried := carryOverChecks([]queries.EnvironmentCheck{legacy}, nil, []checker.UnavailableSource{froshUnavailable})
	if len(carried) != 1 {
		t.Fatalf("expected the legacy check carried over, got %+v", carried)
	}
	if carried[0].MessageKey != "Elasticsearch is not reachable" {
		t.Fatalf("expected the rendered message kept as the fallback, got %q", carried[0].MessageKey)
	}
}
