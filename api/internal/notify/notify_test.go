package notify

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTranslatorInterpolatesAndFallsBack(t *testing.T) {
	tr := NewTranslator()

	assert.Equal(t,
		"Status changed from green to red",
		tr.T("en", "notification.statusDegraded.message", map[string]any{"from": "green", "to": "red"}))

	assert.Equal(t,
		"Status von green auf red geändert",
		tr.T("de", "notification.statusDegraded.message", map[string]any{"from": "green", "to": "red"}))

	// Unknown locale falls back to the default locale catalog.
	assert.Equal(t,
		"Environment: Shop could not be updated",
		tr.T("fr", "notification.authError.title", map[string]any{"name": "Shop"}))

	// Unknown key returns the raw key rather than failing.
	assert.Equal(t, "does.not.exist", tr.T("en", "does.not.exist", nil))
}

func TestTranslatorAdvisoryDetectedSingularAndPlural(t *testing.T) {
	tr := NewTranslator()

	assert.Equal(t, "1 new advisory affects this environment",
		tr.T("en", "notification.advisoryDetected.messageOne", map[string]any{"count": 1}))
	assert.Equal(t, "3 new advisories affect this environment",
		tr.T("en", "notification.advisoryDetected.message", map[string]any{"count": 3}))
	assert.Equal(t, "1 new security advisory affects Demo · Production",
		tr.T("en", "email.advisoryDetected.subjectOne", map[string]any{"name": "Demo · Production"}))
	assert.Equal(t, "2 new security advisories affect Demo · Production",
		tr.T("en", "email.advisoryDetected.subject", map[string]any{"count": 2, "name": "Demo · Production"}))

	assert.Equal(t, "1 neue Meldung betrifft diese Umgebung",
		tr.T("de", "notification.advisoryDetected.messageOne", nil))
	assert.Equal(t, "High: SSE buffer (CVE-2026-1) — mcp/sdk 1.2.3",
		tr.T("en", "check.security.advisoryAlert", map[string]any{
			"severity": "High", "title": "SSE buffer", "id": "CVE-2026-1",
			"package": "mcp/sdk", "installedVersion": "1.2.3",
		}))
}

func TestTranslatorPostQuantumHTTPS(t *testing.T) {
	tr := NewTranslator()
	params := map[string]any{"group": "X25519MLKEM768"}
	assert.Equal(t, "HTTPS supports post-quantum key exchange (X25519MLKEM768).",
		tr.T("en", "check.https.postQuantumSupported", params))
	assert.Equal(t, "HTTPS unterstützt einen Post-Quanten-Schlüsselaustausch (X25519MLKEM768).",
		tr.T("de", "check.https.postQuantumSupported", params))
	for _, locale := range []string{"en", "de"} {
		assert.Contains(t, tr.T(locale, "check.https.postQuantumUnsupported", nil), "TLS 1.3")
	}
}

func TestTranslatorCertificateExpiry(t *testing.T) {
	tr := NewTranslator()
	params := map[string]any{"name": "Demo", "expiresAt": "2027-01-01T00:00:00Z"}
	assert.Equal(t, "HTTPS certificate is valid until 2027-01-01T00:00:00Z.", tr.T("en", "check.https.certificateValid", params))
	assert.Equal(t, "HTTPS-Zertifikat ist bis 2027-01-01T00:00:00Z gültig.", tr.T("de", "check.https.certificateValid", params))
	for _, locale := range []string{"en", "de"} {
		for _, key := range []string{"check.https.certificateExpiring", "notification.certificateExpiring.message"} {
			assert.Contains(t, tr.T(locale, key, params), "2027-01-01T00:00:00Z")
			threshold := map[string]string{"en": "less than 7 days remaining", "de": "weniger als 7 Tage verbleibend"}[locale]
			assert.Contains(t, tr.T(locale, key, params), threshold)
		}
		assert.Contains(t, tr.T(locale, "notification.certificateExpiring.title", params), "Demo")
		assert.Contains(t, tr.T(locale, "email.certificateExpiring.subject", params), "Demo")
	}
}

func TestFrontendURLResolvesKnownRoutes(t *testing.T) {
	assert.Equal(t, "https://app.example.test/app/environments/42",
		frontendURL("https://app.example.test/", Link{
			Name:   "account.environments.detail",
			Params: map[string]string{"environmentId": "42"},
		}))
	assert.Equal(t, "https://app.example.test/app/advisories/CVE-2026-1",
		frontendURL("https://app.example.test", Link{
			Name:   "account.advisories.detail",
			Params: map[string]string{"id": "CVE-2026-1"},
		}))
	assert.Equal(t, "https://app.example.test/app/environments/42/accounts",
		frontendURL("https://app.example.test", Link{
			Name:   "account.environments.detail.accounts",
			Params: map[string]string{"environmentId": "42"},
		}))
	assert.Empty(t, frontendURL("https://app.example.test", Link{Name: "account.dashboard"}))
	assert.Empty(t, frontendURL("", Link{Name: "account.advisories.detail", Params: map[string]string{"id": "x"}}))
}

func TestActionTextKey(t *testing.T) {
	assert.Equal(t, "email.viewEnvironment", actionTextKey("account.environments.detail"))
	assert.Equal(t, "email.viewEnvironment", actionTextKey("account.environments.detail.accounts"))
	assert.Equal(t, "email.viewAdvisory", actionTextKey("account.advisories.detail"))
	assert.Equal(t, "email.viewDetails", actionTextKey("account.dashboard"))
}

// recordingChannel captures every Send for assertions.
type recordingChannel struct {
	name ChannelName
	mu   sync.Mutex
	sent []RenderedMessage
	// err, when set, makes every send fail, standing in for an unreachable
	// SMTP server or a failing in-app insert.
	err error
}

func (c *recordingChannel) Name() ChannelName { return c.name }

func (c *recordingChannel) Send(_ context.Context, _ Recipient, _ Event, msg RenderedMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	c.sent = append(c.sent, msg)
	return nil
}

// fakeLocker grants the first acquire of a key and denies subsequent ones,
// mimicking the dedup lock.
type fakeLocker struct {
	mu   sync.Mutex
	held map[string]bool
	// err, when set, makes every acquire fail with an unknown lock state.
	err            error
	failAcquireKey string
	releaseBlocked bool
}

func (l *fakeLocker) acquire(_ context.Context, key string, _ time.Duration) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return false, l.err
	}
	if key == l.failAcquireKey {
		return false, assert.AnError
	}
	if l.held == nil {
		l.held = map[string]bool{}
	}
	if l.held[key] {
		return false, nil
	}
	l.held[key] = true
	return true, nil
}

func (l *fakeLocker) release(_ context.Context, key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.releaseBlocked {
		delete(l.held, key)
	}
}

func newTestDispatcher(inApp, email *recordingChannel, locker lockAcquirer) *Dispatcher {
	return &Dispatcher{
		tr:     NewTranslator(),
		prefs:  defaultResolver{},
		locker: locker,
		channels: map[ChannelName]Channel{
			ChannelInApp: inApp,
			ChannelEmail: email,
		},
	}
}

func degradeEvent() Event {
	return Event{
		Type:       EventStatusDegraded,
		Level:      LevelWarning,
		DedupKey:   "environment.change-status.1",
		TitleKey:   "notification.statusDegraded.title",
		MessageKey: "notification.statusDegraded.message",
		Params:     map[string]any{"name": "Shop", "from": "green", "to": "yellow"},
	}
}

func TestDispatchRendersPerRecipientLocale(t *testing.T) {
	inApp := &recordingChannel{name: ChannelInApp}
	email := &recordingChannel{name: ChannelEmail}
	d := newTestDispatcher(inApp, email, &fakeLocker{})

	d.Dispatch(context.Background(), degradeEvent(), []Recipient{
		{ID: "u1", Locale: "en"},
		{ID: "u2", Locale: "de"},
	})

	require.Len(t, inApp.sent, 2)
	assert.Equal(t, "Status changed from green to yellow", inApp.sent[0].Body)
	assert.Equal(t, "Status von green auf yellow geändert", inApp.sent[1].Body)
}

func TestDispatchEmailDedupGatesEmailOnly(t *testing.T) {
	inApp := &recordingChannel{name: ChannelInApp}
	email := &recordingChannel{name: ChannelEmail}
	d := newTestDispatcher(inApp, email, &fakeLocker{})

	recipients := []Recipient{{ID: "u1", Locale: "en"}}

	// First dispatch acquires the lock: both channels fire.
	d.Dispatch(context.Background(), degradeEvent(), recipients)
	// Second dispatch is deduped: in-app re-records, email is suppressed.
	d.Dispatch(context.Background(), degradeEvent(), recipients)

	assert.Len(t, inApp.sent, 2, "in-app re-records idempotently")
	assert.Len(t, email.sent, 1, "email is deduped")
}

func TestDispatchPendingEmailCannotCountAsDelivered(t *testing.T) {
	event := degradeEvent()
	key := "alert_" + event.DedupKey
	locker := &fakeLocker{held: map[string]bool{key: true}}
	inApp := &recordingChannel{name: ChannelInApp}
	email := &recordingChannel{name: ChannelEmail}
	d := newTestDispatcher(inApp, email, locker)
	recipients := []Recipient{{ID: "u1", Locale: "en"}}
	result := d.Dispatch(t.Context(), event, recipients)
	assert.Equal(t, 1, result.Delivered)
	assert.Equal(t, 1, result.Failed)
	assert.Zero(t, result.Skipped)
	assert.False(t, result.Delivery(), "an in-app send cannot settle an in-progress email")
	assert.Empty(t, email.sent)
	locker.release(t.Context(), key)
	result = d.Dispatch(t.Context(), event, recipients)
	assert.True(t, result.Delivery())
	assert.Len(t, email.sent, 1)
	result = d.Dispatch(t.Context(), event, recipients)
	assert.True(t, result.Delivery(), "a completed email is safely deduped")
	assert.Equal(t, 1, result.Skipped)
	assert.Len(t, email.sent, 1)
}

func TestDispatchFailedEmailCleanupDoesNotCreateCompletion(t *testing.T) {
	event := degradeEvent()
	key := "alert_" + event.DedupKey
	locker := &fakeLocker{releaseBlocked: true}
	inApp := &recordingChannel{name: ChannelInApp}
	email := &recordingChannel{name: ChannelEmail, err: assert.AnError}
	d := newTestDispatcher(inApp, email, locker)
	recipients := []Recipient{{ID: "u1", Locale: "en"}}
	result := d.Dispatch(t.Context(), event, recipients)
	assert.False(t, result.Delivery())
	assert.True(t, locker.held[key])
	assert.False(t, locker.held[key+"_completed"])
	email.err = nil
	result = d.Dispatch(t.Context(), event, recipients)
	assert.False(t, result.Delivery(), "the stale lock is not proof of successful email delivery")
	assert.False(t, locker.held[key+"_completed"])
	locker.releaseBlocked = false
	locker.release(t.Context(), key)
	result = d.Dispatch(t.Context(), event, recipients)
	assert.True(t, result.Delivery())
	assert.True(t, locker.held[key+"_completed"])
	assert.Len(t, email.sent, 1)
}

func TestDispatchSuccessfulEmailCleanupFailureKeepsCompletion(t *testing.T) {
	locker := &fakeLocker{releaseBlocked: true}
	inApp := &recordingChannel{name: ChannelInApp}
	email := &recordingChannel{name: ChannelEmail}
	d := newTestDispatcher(inApp, email, locker)
	recipients := []Recipient{{ID: "u1", Locale: "en"}}
	assert.True(t, d.Dispatch(t.Context(), degradeEvent(), recipients).Delivery())
	result := d.Dispatch(t.Context(), degradeEvent(), recipients)
	assert.True(t, result.Delivery(), "a cleanup failure must not resend a successfully delivered email")
	assert.Equal(t, 1, result.Skipped)
	assert.Len(t, email.sent, 1)
}

func TestDispatchEmailCompletionWriteFailureRemainsRetryable(t *testing.T) {
	event := degradeEvent()
	key := "alert_" + event.DedupKey
	locker := &fakeLocker{failAcquireKey: key + "_completed"}
	inApp := &recordingChannel{name: ChannelInApp}
	email := &recordingChannel{name: ChannelEmail}
	d := newTestDispatcher(inApp, email, locker)
	recipients := []Recipient{{ID: "u1", Locale: "en"}}
	result := d.Dispatch(t.Context(), event, recipients)
	assert.False(t, result.Delivery())
	assert.Equal(t, 1, result.Failed)
	assert.False(t, locker.held[key])
	assert.False(t, locker.held[key+"_completed"])
	locker.failAcquireKey = ""
	assert.True(t, d.Dispatch(t.Context(), event, recipients).Delivery())
	assert.Len(t, email.sent, 2)
}

type completingEmailLocker struct {
	fakeLocker
}

func (l *completingEmailLocker) acquire(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	acquired, err := l.fakeLocker.acquire(ctx, key, ttl)
	if acquired {
		l.mu.Lock()
		l.held[key+"_completed"] = true
		l.mu.Unlock()
	}
	return acquired, err
}

func TestDispatchEmailRechecksCompletionAfterClaim(t *testing.T) {
	locker := &completingEmailLocker{}
	inApp := &recordingChannel{name: ChannelInApp}
	email := &recordingChannel{name: ChannelEmail}
	d := newTestDispatcher(inApp, email, locker)
	result := d.Dispatch(t.Context(), degradeEvent(), []Recipient{{ID: "u1", Locale: "en"}})
	assert.True(t, result.Delivery())
	assert.Equal(t, 1, result.Skipped)
	assert.Empty(t, email.sent, "an email completed during lock acquisition must not be resent")
}

// deadlineChannel records whether each send's context carried a deadline.
type deadlineChannel struct {
	name      ChannelName
	mu        sync.Mutex
	deadlines []bool
}

func (c *deadlineChannel) Name() ChannelName { return c.name }

func (c *deadlineChannel) Send(ctx context.Context, _ Recipient, _ Event, _ RenderedMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := ctx.Deadline()
	c.deadlines = append(c.deadlines, ok)
	return nil
}

func TestDispatchEmailBudgetDoesNotBoundInApp(t *testing.T) {
	inApp := &deadlineChannel{name: ChannelInApp}
	email := &deadlineChannel{name: ChannelEmail}
	d := &Dispatcher{
		tr:       NewTranslator(),
		prefs:    defaultResolver{},
		locker:   &fakeLocker{},
		channels: map[ChannelName]Channel{ChannelInApp: inApp, ChannelEmail: email},
	}
	recipients := []Recipient{{ID: "u1", Locale: "en"}, {ID: "u2", Locale: "en"}}

	res := d.Dispatch(t.Context(), degradeEvent(), recipients)

	assert.True(t, res.Delivery())
	assert.Equal(t, []bool{false, false}, inApp.deadlines, "in-app sends keep the caller's context")
	assert.Equal(t, []bool{true, true}, email.deadlines, "email sends are bounded by the claim")
}

// claimObservingChannel records whether the email claim was held during each
// send.
type claimObservingChannel struct {
	name   ChannelName
	locker *fakeLocker
	key    string
	held   []bool
}

func (c *claimObservingChannel) Name() ChannelName { return c.name }

func (c *claimObservingChannel) Send(_ context.Context, _ Recipient, _ Event, _ RenderedMessage) error {
	c.locker.mu.Lock()
	defer c.locker.mu.Unlock()
	c.held = append(c.held, c.locker.held[c.key])
	return nil
}

func TestDispatchInAppRunsOutsideEmailClaim(t *testing.T) {
	event := degradeEvent()
	key := "alert_" + event.DedupKey
	locker := &fakeLocker{}
	inApp := &claimObservingChannel{name: ChannelInApp, locker: locker, key: key}
	email := &claimObservingChannel{name: ChannelEmail, locker: locker, key: key}
	d := &Dispatcher{
		tr:       NewTranslator(),
		prefs:    defaultResolver{},
		locker:   locker,
		channels: map[ChannelName]Channel{ChannelInApp: inApp, ChannelEmail: email},
	}

	res := d.Dispatch(t.Context(), event, []Recipient{{ID: "u1", Locale: "en"}, {ID: "u2", Locale: "en"}})

	assert.True(t, res.Delivery())
	assert.Equal(t, []bool{true, true}, email.held, "emails are sent under the claim")
	assert.Equal(t, []bool{false, false}, inApp.held, "a slow in-app write cannot outlast the claim")
	assert.True(t, locker.held[key+"_completed"])
}

func TestDispatchDisabledEmailDoesNotFailOnPendingAttempt(t *testing.T) {
	event := statusEvent()
	event.DedupKey = "disabled-email"
	locker := &fakeLocker{held: map[string]bool{"alert_" + event.DedupKey: true}}
	inApp := &recordingChannel{name: ChannelInApp}
	email := &recordingChannel{name: ChannelEmail}
	d := newTestDispatcher(inApp, email, locker)
	d.prefs = queryResolver{q: fakePrefStore{prefs: []queries.NotificationPreference{pref("global", "", "", "email", false)}}}
	result := d.Dispatch(t.Context(), event, []Recipient{{ID: "u1", Locale: "en"}})
	assert.True(t, result.Delivery(), "disabled email is not pending delivery")
	assert.Empty(t, email.sent)
}

func TestDispatchDataFetchErrorEmails(t *testing.T) {
	inApp := &recordingChannel{name: ChannelInApp}
	email := &recordingChannel{name: ChannelEmail}
	d := newTestDispatcher(inApp, email, &fakeLocker{})

	dataFetch := Event{
		Type:       EventDataFetchError,
		Level:      LevelError,
		DedupKey:   "environment.not.updated_1",
		TitleKey:   "notification.dataFetchError.title",
		MessageKey: "notification.dataFetchError.message",
		Params:     map[string]any{"name": "Shop"},
	}
	recipients := []Recipient{{ID: "u1", Locale: "en"}}

	// Data-fetch errors now deliver on both channels, with the email deduped.
	d.Dispatch(context.Background(), dataFetch, recipients)
	d.Dispatch(context.Background(), dataFetch, recipients)

	assert.Len(t, inApp.sent, 2, "in-app re-records idempotently")
	assert.Len(t, email.sent, 1, "email fires once then is deduped")
}

// DispatchResult is what lets a caller tell a delivered alert from a lost one.
// Callers that persist an "already told them" marker consult it before writing,
// so a channel failure is retried instead of being recorded as sent.
func TestDispatchResultReportsDeliveryOutcome(t *testing.T) {
	recipients := []Recipient{{ID: "u1", Locale: "en"}}

	t.Run("all channels deliver", func(t *testing.T) {
		inApp := &recordingChannel{name: ChannelInApp}
		email := &recordingChannel{name: ChannelEmail}
		d := newTestDispatcher(inApp, email, &fakeLocker{})

		res := d.Dispatch(context.Background(), degradeEvent(), recipients)

		assert.Zero(t, res.Failed)
		assert.Positive(t, res.Delivered)
		assert.True(t, res.Delivery(), "a clean dispatch is safe to record as sent")
	})

	t.Run("a failing channel is reported", func(t *testing.T) {
		inApp := &recordingChannel{name: ChannelInApp, err: assert.AnError}
		email := &recordingChannel{name: ChannelEmail}
		d := newTestDispatcher(inApp, email, &fakeLocker{})

		res := d.Dispatch(context.Background(), degradeEvent(), recipients)

		assert.Equal(t, 1, res.Failed)
		assert.False(t, res.Delivery(), "a partial failure must not be recorded as sent")
	})

	t.Run("every channel failing is reported", func(t *testing.T) {
		inApp := &recordingChannel{name: ChannelInApp, err: assert.AnError}
		email := &recordingChannel{name: ChannelEmail, err: assert.AnError}
		d := newTestDispatcher(inApp, email, &fakeLocker{})

		res := d.Dispatch(context.Background(), degradeEvent(), recipients)

		assert.Zero(t, res.Delivered)
		assert.Positive(t, res.Failed)
		assert.False(t, res.Delivery())
	})

	t.Run("no recipients is not a failure", func(t *testing.T) {
		inApp := &recordingChannel{name: ChannelInApp}
		email := &recordingChannel{name: ChannelEmail}
		d := newTestDispatcher(inApp, email, &fakeLocker{})

		res := d.Dispatch(context.Background(), degradeEvent(), nil)

		assert.Zero(t, res.Failed)
		assert.Zero(t, res.Delivered)
		assert.False(t, res.Delivery(), "nothing was delivered, but nothing needs retrying either")
	})
}

// A dedup lock guarding a delivery that failed must not outlive the attempt.
// Held for its full TTL it would make the retry skip email, report nothing
// failed, and let the caller mark the alert as sent -- losing it.
func TestDispatchReleasesEmailLockWhenTheSendFails(t *testing.T) {
	locker := &fakeLocker{}
	inApp := &recordingChannel{}
	email := &recordingChannel{err: errors.New("smtp unreachable")}
	d := newTestDispatcher(inApp, email, locker)

	ev := Event{
		Type: EventStatusDegraded, DedupKey: "env-1",
		TitleKey:   "notification.statusDegraded.title",
		MessageKey: "notification.statusDegraded.message",
	}
	recipients := []Recipient{{ID: "u1", Email: "u1@example.com"}}

	first := d.Dispatch(context.Background(), ev, recipients)
	if first.Failed == 0 {
		t.Fatal("expected the email delivery to fail")
	}

	// The retry must get the email channel again rather than find it deduped.
	email.err = nil
	second := d.Dispatch(context.Background(), ev, recipients)
	if second.Failed != 0 {
		t.Fatalf("retry failed: %+v", second)
	}
	// recordingChannel only records successful sends, so this is exactly the
	// retry. Without releasing the lock it would be 0: the retry would find the
	// channel deduped, report nothing failed, and the alert would be lost.
	if len(email.sent) != 1 {
		t.Fatalf("email channel recorded %d sends, want the retry to have got through", len(email.sent))
	}
}

// A successful send keeps the lock, which is what suppresses a second mail for
// the same event within the dedup window.
func TestDispatchKeepsEmailLockWhenTheSendSucceeds(t *testing.T) {
	locker := &fakeLocker{}
	inApp := &recordingChannel{}
	email := &recordingChannel{}
	d := newTestDispatcher(inApp, email, locker)

	ev := Event{
		Type: EventStatusDegraded, DedupKey: "env-2",
		TitleKey:   "notification.statusDegraded.title",
		MessageKey: "notification.statusDegraded.message",
	}
	recipients := []Recipient{{ID: "u1", Email: "u1@example.com"}}

	d.Dispatch(context.Background(), ev, recipients)
	d.Dispatch(context.Background(), ev, recipients)

	if len(email.sent) != 1 {
		t.Fatalf("email channel saw %d sends, want the second one deduped", len(email.sent))
	}
}

// An unreachable lock store is not the same as a held lock. Counting it as a
// skip would let a caller record the alert as delivered and never retry it.
func TestDispatchCountsAnUnknownDedupStateAsFailed(t *testing.T) {
	locker := &fakeLocker{err: errors.New("lock table unreachable")}
	inApp := &recordingChannel{name: ChannelInApp}
	email := &recordingChannel{name: ChannelEmail}
	d := newTestDispatcher(inApp, email, locker)

	res := d.Dispatch(context.Background(), degradeEvent(), []Recipient{{ID: "u1", Locale: "en"}})

	if res.Failed == 0 {
		t.Fatalf("expected the unsent email to count as failed, got %+v", res)
	}
	if len(email.sent) != 0 {
		t.Error("the email must not be sent while the dedup state is unknown")
	}
	// The in-app entry still lands; only the email is in doubt.
	if len(inApp.sent) != 1 {
		t.Errorf("in-app channel sent %d, want 1", len(inApp.sent))
	}
}

func (l *fakeLocker) isHeld(_ context.Context, key string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.held[key], l.err
}
