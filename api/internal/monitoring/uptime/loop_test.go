package uptime

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeRepo struct {
	mu       sync.Mutex
	due      []Monitor
	oldest   *time.Time
	ensured  int
	records  []CheckRecord
	claimLim int

	// owed are the alerts Record reports; sent collects MarkAlertSent calls.
	owed []Alert
	sent []Alert

	// maintenance lists environments inside a maintenance window.
	maintenance map[int32]bool
	// maintenanceErr makes InMaintenance fail.
	maintenanceErr error
}

func (f *fakeRepo) InMaintenance(_ context.Context, environmentID int32, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.maintenance[environmentID], f.maintenanceErr
}

func (f *fakeRepo) EnsureMonitors(context.Context, time.Time, time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensured++
	return nil
}

func (f *fakeRepo) OldestDue(context.Context) (*time.Time, error) { return f.oldest, nil }

func (f *fakeRepo) ClaimDue(_ context.Context, _ time.Time, _ time.Duration, limit int) ([]Monitor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claimLim = limit
	due := f.due
	f.due = nil
	return due, nil
}

func (f *fakeRepo) Record(_ context.Context, r CheckRecord) (RecordResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records = append(f.records, r)
	return RecordResult{Alerts: f.owed}, nil
}

func (f *fakeRepo) MarkAlertSent(_ context.Context, a Alert) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, a)
	return nil
}

type fakeAlerter struct {
	mu     sync.Mutex
	fail   bool
	alerts []Alert
}

func (a *fakeAlerter) Send(_ context.Context, _ int32, alert Alert) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.alerts = append(a.alerts, alert)
	return !a.fail
}

type fakeProber struct{ result Result }

func (p fakeProber) Probe(context.Context, string) Result { return p.result }

type fakeCanaries struct {
	healthy bool
	calls   int
	mu      sync.Mutex
}

func (c *fakeCanaries) Healthy(context.Context) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return c.healthy
}

var testNow = time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)

func runTick(t *testing.T, repo *fakeRepo, prober Prober, canaries Canaries, cfg Config) []CheckRecord {
	t.Helper()
	return runTickWithAlerter(t, repo, prober, canaries, cfg, nil)
}

func runTickWithAlerter(t *testing.T, repo *fakeRepo, prober Prober, canaries Canaries, cfg Config, alerter Alerter) []CheckRecord {
	t.Helper()
	l := NewLoop(cfg, repo, prober, canaries, alerter)
	l.now = func() time.Time { return testNow }
	ctx := context.Background()
	l.tick(ctx, ctx)
	l.wg.Wait()
	return repo.records
}

func TestTickCountsFailureAndSchedulesRecheck(t *testing.T) {
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, URL: "https://shop.example", State: State{Status: StatusUp}}}}
	canaries := &fakeCanaries{healthy: true}

	records := runTick(t, repo, fakeProber{Result{Err: "timeout"}}, canaries, Config{})

	require.Len(t, records, 1)
	r := records[0]
	assert.Equal(t, int32(7), r.EnvironmentID)
	assert.Equal(t, State{Status: StatusUp, Failures: 1}, r.State)
	require.NotNil(t, r.NextCheckAt)
	assert.Equal(t, testNow.Add(15*time.Second), *r.NextCheckAt)
	assert.Equal(t, "timeout", r.Result.Err)
	assert.Equal(t, 1, canaries.calls)
	assert.Equal(t, 1, repo.ensured)
	assert.Equal(t, 50, repo.claimLim)
}

func TestTickOpensIncidentOnThirdFailure(t *testing.T) {
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: State{Status: StatusUp, Failures: 2}}}}
	records := runTick(t, repo, fakeProber{Result{StatusCode: 503, Err: "HTTP 503"}}, &fakeCanaries{healthy: true}, Config{})

	require.Len(t, records, 1)
	assert.Equal(t, TransitionDown, records[0].Transition)
	assert.Equal(t, StatusDown, records[0].State.Status)
	assert.Nil(t, records[0].NextCheckAt)
}

func TestTickDoesNotCountFailureWhenCanariesFail(t *testing.T) {
	start := State{Status: StatusUp, Failures: 2}
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: start}}}
	records := runTick(t, repo, fakeProber{Result{Err: "timeout"}}, &fakeCanaries{healthy: false}, Config{})

	require.Len(t, records, 1)
	assert.Equal(t, start, records[0].State, "state is kept as it was")
	assert.Equal(t, TransitionNone, records[0].Transition)
	assert.Nil(t, records[0].NextCheckAt)
	assert.Equal(t, "timeout", records[0].Result.Err, "the last result is still shown")
	assert.True(t, records[0].Skipped, "history shows it as no data")
}

func TestTickDoesNotCountFailureWhileDeploymentSettles(t *testing.T) {
	deployed := testNow.Add(-2 * time.Minute)
	start := State{Status: StatusUp, Failures: 2}
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: start, LastDeploymentEnd: &deployed}}}
	canaries := &fakeCanaries{healthy: true}
	records := runTick(t, repo, fakeProber{Result{Err: "HTTP 502"}}, canaries, Config{DeploymentSettle: 5 * time.Minute})

	require.Len(t, records, 1)
	assert.Equal(t, start, records[0].State)
	assert.Zero(t, canaries.calls, "no canary round is needed")

	// After the settle window the same failure counts.
	old := testNow.Add(-10 * time.Minute)
	repo = &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: start, LastDeploymentEnd: &old}}}
	records = runTick(t, repo, fakeProber{Result{Err: "HTTP 502"}}, canaries, Config{DeploymentSettle: 5 * time.Minute})
	assert.Equal(t, TransitionDown, records[0].Transition)
}

func TestTickDoesNotCountFailureDuringMaintenance(t *testing.T) {
	start := State{Status: StatusUp, Failures: 2}
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: start}}, maintenance: map[int32]bool{7: true}}
	canaries := &fakeCanaries{healthy: true}
	records := runTick(t, repo, fakeProber{Result{Err: "HTTP 503"}}, canaries, Config{})

	require.Len(t, records, 1)
	assert.Equal(t, start, records[0].State, "no incident opens during maintenance")
	assert.True(t, records[0].Skipped)
	assert.Zero(t, canaries.calls)
}

func TestTickDoesNotCountBlockedChecks(t *testing.T) {
	start := State{Status: StatusUp, Failures: 2}
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: start}}}
	canaries := &fakeCanaries{healthy: true}
	records := runTick(t, repo, fakeProber{Result{Err: "HTTP 403", StatusCode: 403, Blocked: true}}, canaries, Config{})

	require.Len(t, records, 1)
	assert.Equal(t, start, records[0].State, "a refused check is not downtime")
	assert.Equal(t, TransitionNone, records[0].Transition)
	assert.True(t, records[0].Skipped)
	assert.Zero(t, canaries.calls)
}

func TestTickDoesNotCountFailureWhenMaintenanceIsUnknown(t *testing.T) {
	start := State{Status: StatusUp, Failures: 2}
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: start}}, maintenanceErr: errors.New("connection reset")}
	records := runTick(t, repo, fakeProber{Result{Err: "HTTP 503"}}, &fakeCanaries{healthy: true}, Config{})

	require.Len(t, records, 1)
	assert.True(t, records[0].Skipped, "a failed lookup must not open an outage")
	assert.Equal(t, start, records[0].State)
}

func TestTickMaintenanceFailureBreaksTheRecoveryStreak(t *testing.T) {
	// Down, one healthy check so far, then a 503 inside a maintenance
	// window: the failure opens nothing, but the next success must not be
	// the second in a row.
	start := State{Status: StatusDown, Failures: 0, Successes: 1}
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: start}}, maintenance: map[int32]bool{7: true}}
	records := runTick(t, repo, fakeProber{Result{Err: "HTTP 503"}}, &fakeCanaries{healthy: true}, Config{})

	require.Len(t, records, 1)
	assert.True(t, records[0].Skipped)
	assert.Equal(t, State{Status: StatusDown}, records[0].State)
	assert.Empty(t, records[0].Transition)
}

func TestTickStartsOverAfterAGapInChecks(t *testing.T) {
	last := testNow.Add(-3 * 24 * time.Hour)
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: State{Status: StatusDown, Failures: 5}, LastCheckedAt: &last}}}
	records := runTick(t, repo, fakeProber{Result{Err: "HTTP 503"}}, &fakeCanaries{healthy: true}, Config{})

	require.Len(t, records, 1)
	require.NotNil(t, records[0].GapSince)
	assert.True(t, records[0].GapSince.Equal(last))
	assert.Equal(t, State{Status: StatusUnknown, Failures: 1}, records[0].State, "the old outage no longer counts")
	assert.Empty(t, records[0].Transition)
}

func TestTickKeepsAnOutageWithoutAGap(t *testing.T) {
	last := testNow.Add(-5 * time.Minute)
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: State{Status: StatusDown, Failures: 5}, LastCheckedAt: &last}}}
	records := runTick(t, repo, fakeProber{Result{Err: "HTTP 503"}}, &fakeCanaries{healthy: true}, Config{})

	require.Len(t, records, 1)
	assert.Nil(t, records[0].GapSince)
	assert.Equal(t, StatusDown, records[0].State.Status)
}

func TestTickHoldsFailuresWhenBehindSchedule(t *testing.T) {
	oldest := testNow.Add(-3 * time.Minute)
	start := State{Status: StatusUp, Failures: 2}
	repo := &fakeRepo{oldest: &oldest, due: []Monitor{{EnvironmentID: 7, State: start}}}
	records := runTick(t, repo, fakeProber{Result{Err: "timeout"}}, &fakeCanaries{healthy: true}, Config{})

	require.Len(t, records, 1)
	assert.Equal(t, start, records[0].State)
}

func TestTickSuccessIsAlwaysCounted(t *testing.T) {
	oldest := testNow.Add(-3 * time.Minute)
	repo := &fakeRepo{oldest: &oldest, due: []Monitor{{EnvironmentID: 7, State: State{Status: StatusDown, Successes: 1}}}}
	canaries := &fakeCanaries{healthy: false}
	records := runTick(t, repo, fakeProber{Result{OK: true, StatusCode: 200}}, canaries, Config{})

	require.Len(t, records, 1)
	assert.Equal(t, TransitionUp, records[0].Transition)
	assert.Zero(t, canaries.calls)
}

func TestTickClaimsOnlyFreeSlots(t *testing.T) {
	repo := &fakeRepo{}
	l := NewLoop(Config{MaxConcurrent: 4}, repo, fakeProber{}, nil, nil)
	l.now = func() time.Time { return testNow }
	l.inFlight.Store(3)
	ctx := context.Background()
	l.tick(ctx, ctx)
	assert.Equal(t, 1, repo.claimLim)
}

func TestStartAndStop(t *testing.T) {
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 1}}}
	l := NewLoop(Config{TickInterval: time.Hour}, repo, fakeProber{Result{OK: true, StatusCode: 200}}, nil, nil)
	l.Start(context.Background())
	l.Stop()
	l.Stop()
	repo.mu.Lock()
	defer repo.mu.Unlock()
	assert.Len(t, repo.records, 1, "the immediate first tick ran and was drained")
}

func TestTickSendsOwedAlertsAndMarksThem(t *testing.T) {
	owed := []Alert{{Kind: AlertDown, IncidentID: 1, StartedAt: testNow, Reason: "timeout"}}

	// Delivered: marked sent.
	alerter := &fakeAlerter{}
	repo := &fakeRepo{owed: owed, due: []Monitor{{EnvironmentID: 7, State: State{Status: StatusUp, Failures: 2}}}}
	runTickWithAlerter(t, repo, fakeProber{Result{Err: "timeout"}}, &fakeCanaries{healthy: true}, Config{}, alerter)
	assert.Equal(t, owed, alerter.alerts)
	assert.Equal(t, owed, repo.sent)

	// Not delivered: left owed, so the next check retries it.
	alerter = &fakeAlerter{fail: true}
	repo = &fakeRepo{owed: owed, due: []Monitor{{EnvironmentID: 7, State: State{Status: StatusDown, Failures: 3}}}}
	runTickWithAlerter(t, repo, fakeProber{Result{Err: "timeout"}}, &fakeCanaries{healthy: true}, Config{}, alerter)
	assert.Len(t, alerter.alerts, 1)
	assert.Empty(t, repo.sent)

	// Without an alerter nothing is sent or marked.
	repo = &fakeRepo{owed: owed, due: []Monitor{{EnvironmentID: 7, State: State{Status: StatusUp}}}}
	runTick(t, repo, fakeProber{Result{OK: true, StatusCode: 200}}, nil, Config{})
	assert.Empty(t, repo.sent)
}
