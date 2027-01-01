package uptime

import (
	"context"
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

	incidentStart *time.Time
	// incidentOpen and noIncident make Record report that another check
	// already opened or closed the incident.
	incidentOpen bool
	noIncident   bool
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
	return RecordResult{
		Opened:            r.Transition == TransitionDown && !f.incidentOpen,
		Resolved:          r.Transition == TransitionUp && !f.noIncident,
		IncidentStartedAt: f.incidentStart,
	}, nil
}

type alert struct {
	kind      string
	env       int32
	reason    string
	downSince *time.Time
}

type fakeAlerter struct {
	mu     sync.Mutex
	alerts []alert
}

func (a *fakeAlerter) Down(_ context.Context, env int32, res Result, _ time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.alerts = append(a.alerts, alert{kind: "down", env: env, reason: res.Err})
}

func (a *fakeAlerter) Recovered(_ context.Context, env int32, downSince *time.Time, _ time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.alerts = append(a.alerts, alert{kind: "up", env: env, downSince: downSince})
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

func TestTickAlertsOnTransitionsOnly(t *testing.T) {
	alerter := &fakeAlerter{}

	// A first failure alerts nobody.
	repo := &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: State{Status: StatusUp}}}}
	runTickWithAlerter(t, repo, fakeProber{Result{Err: "timeout"}}, &fakeCanaries{healthy: true}, Config{}, alerter)
	assert.Empty(t, alerter.alerts)

	// The third failure alerts once.
	repo = &fakeRepo{due: []Monitor{{EnvironmentID: 7, State: State{Status: StatusUp, Failures: 2}}}}
	runTickWithAlerter(t, repo, fakeProber{Result{Err: "timeout"}}, &fakeCanaries{healthy: true}, Config{}, alerter)
	require.Len(t, alerter.alerts, 1)
	assert.Equal(t, alert{kind: "down", env: 7, reason: "timeout"}, alerter.alerts[0])

	// A failure the canaries explain alerts nobody.
	repo = &fakeRepo{due: []Monitor{{EnvironmentID: 8, State: State{Status: StatusUp, Failures: 2}}}}
	runTickWithAlerter(t, repo, fakeProber{Result{Err: "timeout"}}, &fakeCanaries{healthy: false}, Config{}, alerter)
	assert.Len(t, alerter.alerts, 1)

	// Recovery passes on when the incident started.
	started := testNow.Add(-20 * time.Minute)
	repo = &fakeRepo{incidentStart: &started, due: []Monitor{{EnvironmentID: 7, State: State{Status: StatusDown, Successes: 1}}}}
	runTickWithAlerter(t, repo, fakeProber{Result{OK: true, StatusCode: 200}}, nil, Config{}, alerter)
	require.Len(t, alerter.alerts, 2)
	assert.Equal(t, "up", alerter.alerts[1].kind)
	assert.Equal(t, &started, alerter.alerts[1].downSince)

	// A transition another check already stored alerts nobody.
	repo = &fakeRepo{incidentOpen: true, due: []Monitor{{EnvironmentID: 9, State: State{Status: StatusUp, Failures: 2}}}}
	runTickWithAlerter(t, repo, fakeProber{Result{Err: "timeout"}}, &fakeCanaries{healthy: true}, Config{}, alerter)
	repo = &fakeRepo{noIncident: true, due: []Monitor{{EnvironmentID: 9, State: State{Status: StatusDown, Successes: 1}}}}
	runTickWithAlerter(t, repo, fakeProber{Result{OK: true, StatusCode: 200}}, nil, Config{}, alerter)
	assert.Len(t, alerter.alerts, 2)
}
