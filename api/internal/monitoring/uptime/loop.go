package uptime

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/metrics"
)

// Monitor is one environment as claimed for a check.
type Monitor struct {
	EnvironmentID int32
	URL           string
	State         State
	// LastDeploymentEnd is when the environment's latest recorded deployment
	// finished, if any.
	LastDeploymentEnd *time.Time
	// LastCheckedAt is when the previous check finished, if any.
	LastCheckedAt *time.Time
}

// CheckRecord is what one check writes back.
type CheckRecord struct {
	EnvironmentID int32
	CheckedAt     time.Time
	State         State
	Transition    Transition
	Result        Result
	// Path is the request path of the health check, as the shop's firewall
	// sees it.
	Path string
	// NextCheckAt, when set, pulls the next check forward (a recheck).
	NextCheckAt *time.Time
	// Skipped marks a failed check that did not count against the shop,
	// because Shopmon was behind, a deployment was settling or the canaries
	// were unreachable, or a maintenance window was open. History shows it
	// as no data, not as downtime.
	Skipped bool
	// GapSince is set when checks resume after a gap (see StaleAfter) while
	// the shop was down. Nobody saw what happened in between, so the outage
	// is split: the recorded one ends at that last check and a new one starts
	// now, without new alerts. The shop stays down until checks show it is
	// back, as after any other check.
	GapSince *time.Time
}

// Repository is the persistence the loop needs.
type Repository interface {
	// EnsureMonitors creates state rows for environments without one, with
	// the first check spread randomly over spread.
	EnsureMonitors(ctx context.Context, now time.Time, spread time.Duration) error
	// OldestDue returns the oldest next_check_at, or nil without monitors.
	OldestDue(ctx context.Context) (*time.Time, error)
	// ClaimDue claims up to limit due monitors and moves their next check
	// one interval ahead, atomically.
	ClaimDue(ctx context.Context, now time.Time, interval time.Duration, limit int) ([]Monitor, error)
	// Record stores a check result, opening or resolving the incident on a
	// transition and keeping the environment status in step, all in one
	// transaction.
	Record(ctx context.Context, record CheckRecord) (RecordResult, error)
	// MarkAlertSent records that an incident alert reached everyone.
	MarkAlertSent(ctx context.Context, alert Alert) error
	// InMaintenance reports whether a planned maintenance window is open at
	// the given moment.
	InMaintenance(ctx context.Context, environmentID int32, at time.Time) (bool, error)
}

// RecordResult reports what Record changed beyond the state row.
type RecordResult struct {
	// Alerts are the incident alerts still owed after this record: the one
	// a transition just created, and any earlier one whose delivery failed.
	// Every check of the environment retries them until they are marked
	// sent, so a failed webhook does not lose the alert.
	Alerts []Alert
}

// AlertKind says which of an incident's two alerts is meant.
type AlertKind string

const (
	AlertDown      AlertKind = "down"
	AlertRecovered AlertKind = "recovered"
)

// Alert is one owed incident alert. The incident identifies it, so a retry
// sends under the same dedup key and channels that already got it skip it.
type Alert struct {
	Kind       AlertKind
	IncidentID int32
	StartedAt  time.Time
	// ResolvedAt is set for AlertRecovered.
	ResolvedAt *time.Time
	// Reason is the failure that opened the incident.
	Reason string
}

// Alerter tells people about incidents. It runs after the check is stored,
// so a failed delivery never loses the incident. Send reports whether every
// channel took the alert; only then is it marked sent.
type Alerter interface {
	Send(ctx context.Context, environmentID int32, alert Alert) bool
}

// Config tunes the loop.
type Config struct {
	// Interval between regular checks of one environment.
	Interval time.Duration
	// Timeout bounds one check, including DNS, connect and TLS.
	Timeout time.Duration
	// TickInterval is how often the loop looks for due monitors.
	TickInterval time.Duration
	// MaxConcurrent bounds checks in flight in this worker.
	MaxConcurrent int
	// DeploymentSettle is how long failures after a recorded deployment do
	// not count, matching the post-deployment scrape delay.
	DeploymentSettle time.Duration
	// MaxLag is how far behind schedule the loop may fall before failures
	// stop counting: a slow Shopmon is not evidence about the shops.
	MaxLag time.Duration
	// EnsureEvery is how often state rows are created for new environments.
	EnsureEvery time.Duration
	Rules       Rules
}

func (c Config) withDefaults() Config {
	if c.Interval <= 0 {
		c.Interval = 5 * time.Minute
	}
	if c.Timeout <= 0 {
		c.Timeout = 10 * time.Second
	}
	if c.TickInterval <= 0 {
		c.TickInterval = 5 * time.Second
	}
	if c.MaxConcurrent <= 0 {
		c.MaxConcurrent = 50
	}
	if c.MaxLag <= 0 {
		c.MaxLag = 2 * time.Minute
	}
	if c.EnsureEvery <= 0 {
		c.EnsureEvery = time.Minute
	}
	if c.Rules == (Rules{}) {
		c.Rules = DefaultRules
	}
	return c
}

// Loop claims due monitors, checks them with bounded concurrency and records
// the results. Transitions are stored as incidents, turn the environment red
// while it is down, and are passed to the Alerter.
type Loop struct {
	cfg      Config
	repo     Repository
	prober   Prober
	canaries Canaries
	alerter  Alerter
	now      func() time.Time

	sem      chan struct{}
	inFlight atomic.Int64
	wg       sync.WaitGroup

	lastEnsure time.Time

	stopOnce    sync.Once
	cancelTick  context.CancelFunc
	cancelProbe context.CancelFunc
	tickDone    chan struct{}
}

// NewLoop builds the loop. alerter may be nil to store transitions without
// telling anyone.
func NewLoop(cfg Config, repo Repository, prober Prober, canaries Canaries, alerter Alerter) *Loop {
	cfg = cfg.withDefaults()
	return &Loop{
		cfg:      cfg,
		repo:     repo,
		prober:   prober,
		canaries: canaries,
		alerter:  alerter,
		now:      time.Now,
		sem:      make(chan struct{}, cfg.MaxConcurrent),
	}
}

// Start runs the loop until Stop is called or parent is cancelled.
func (l *Loop) Start(parent context.Context) {
	tickCtx, cancelTick := context.WithCancel(parent)
	// Checks get their own context so a shutdown signal does not throw away
	// results that are a moment from being recorded; Stop bounds the wait.
	probeCtx, cancelProbe := context.WithCancel(context.WithoutCancel(parent))
	l.cancelTick = cancelTick
	l.cancelProbe = cancelProbe
	l.tickDone = make(chan struct{})

	go func() {
		defer close(l.tickDone)
		ticker := time.NewTicker(l.cfg.TickInterval)
		defer ticker.Stop()
		l.tick(tickCtx, probeCtx)
		for {
			select {
			case <-tickCtx.Done():
				return
			case <-ticker.C:
				l.tick(tickCtx, probeCtx)
			}
		}
	}()
	slog.Info("uptime loop started",
		"interval", l.cfg.Interval.String(), "maxConcurrent", l.cfg.MaxConcurrent, "tickInterval", l.cfg.TickInterval.String())
}

// Stop halts scheduling and waits for checks in flight, at most one check
// timeout plus a small margin.
func (l *Loop) Stop() {
	l.stopOnce.Do(func() {
		if l.cancelTick == nil {
			return
		}
		l.cancelTick()
		<-l.tickDone

		done := make(chan struct{})
		go func() {
			l.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(l.cfg.Timeout + 5*time.Second):
			l.cancelProbe()
			<-done
		}
		l.cancelProbe()
	})
}

func (l *Loop) tick(tickCtx, probeCtx context.Context) {
	now := l.now().UTC()

	if l.lastEnsure.IsZero() || now.Sub(l.lastEnsure) >= l.cfg.EnsureEvery {
		if err := l.repo.EnsureMonitors(tickCtx, now, l.cfg.Interval); err != nil {
			slog.Error("uptime: failed to create monitors", "error", err)
		} else {
			l.lastEnsure = now
		}
	}

	lag := time.Duration(0)
	oldest, err := l.repo.OldestDue(tickCtx)
	if err != nil {
		slog.Error("uptime: failed to read check lag", "error", err)
	} else if oldest != nil && now.After(*oldest) {
		lag = now.Sub(*oldest)
	}
	metrics.RecordUptimeLag(tickCtx, lag)
	held := lag > l.cfg.MaxLag
	if held {
		slog.Warn("uptime: checks are behind schedule, failures are not counted", "lag", lag.String())
	}

	free := l.cfg.MaxConcurrent - int(l.inFlight.Load())
	if free <= 0 {
		return
	}
	monitors, err := l.repo.ClaimDue(tickCtx, now, l.cfg.Interval, free)
	if err != nil {
		slog.Error("uptime: failed to claim due monitors", "error", err)
		return
	}

	// Claimed monitors are always checked: the claim already moved their next
	// check ahead. No more were claimed than slots were free, so this never
	// waits long.
	for _, mon := range monitors {
		l.sem <- struct{}{}
		l.inFlight.Add(1)
		l.wg.Go(func() {
			defer func() {
				<-l.sem
				l.inFlight.Add(-1)
			}()
			l.check(probeCtx, mon, held)
		})
	}
}

func (l *Loop) check(ctx context.Context, mon Monitor, held bool) {
	res := l.prober.Probe(ctx, mon.URL)
	checkedAt := l.now().UTC()

	record := CheckRecord{
		EnvironmentID: mon.EnvironmentID,
		CheckedAt:     checkedAt,
		State:         mon.State,
		Result:        res,
		Path:          requestPath(res, mon.URL),
	}
	if mon.State.Status == StatusDown && mon.LastCheckedAt != nil && Stale(*mon.LastCheckedAt, checkedAt) {
		record.GapSince = mon.LastCheckedAt
	}

	if res.OK || (!res.Blocked && l.failureCounts(ctx, mon, checkedAt, held)) {
		decision := l.cfg.Rules.Apply(record.State, res.OK)
		record.State = decision.State
		record.Transition = decision.Transition
		if decision.Recheck {
			next := checkedAt.Add(l.cfg.Rules.RecheckDelay)
			record.NextCheckAt = &next
		}
		if res.OK {
			metrics.RecordUptimeCheck(ctx, metrics.OutcomeOK)
		} else {
			metrics.RecordUptimeCheck(ctx, metrics.OutcomeError)
		}
	} else {
		record.Skipped = true
		// An outage only ends after healthy checks in a row. A failure that
		// is not counted (refused, maintenance, canaries, lag) still breaks that
		// row, so 200, 503, 200 never reports the shop back up.
		if record.State.Status == StatusDown {
			record.State.Successes = 0
		}
		metrics.RecordUptimeCheck(ctx, metrics.OutcomeSkipped)
	}

	result, err := l.repo.Record(ctx, record)
	if err != nil {
		slog.Error("uptime: failed to record check", "environmentId", mon.EnvironmentID, "error", err)
		return
	}

	switch record.Transition {
	case TransitionDown:
		metrics.RecordUptimeTransition(ctx, metrics.UptimeTransitionDown)
		slog.Warn("uptime: environment is down",
			"environmentId", mon.EnvironmentID, "statusCode", res.StatusCode, "error", res.Err)
	case TransitionUp:
		metrics.RecordUptimeTransition(ctx, metrics.UptimeTransitionUp)
		slog.Info("uptime: environment is up again", "environmentId", mon.EnvironmentID)
	}

	if l.alerter == nil {
		return
	}
	for _, alert := range result.Alerts {
		if !l.alerter.Send(ctx, mon.EnvironmentID, alert) {
			slog.Warn("uptime: alert not delivered, retrying on the next check",
				"environmentId", mon.EnvironmentID, "incidentId", alert.IncidentID, "kind", alert.Kind)
			continue
		}
		if err := l.repo.MarkAlertSent(ctx, alert); err != nil {
			slog.Error("uptime: failed to mark alert sent", "environmentId", mon.EnvironmentID, "incidentId", alert.IncidentID, "error", err)
		}
	}
}

// failureCounts reports whether a failed check says something about the
// shop. It does not while Shopmon itself is behind, during planned
// maintenance, while a deployment is settling, or while the canaries show
// Shopmon's own network is broken.
func (l *Loop) failureCounts(ctx context.Context, mon Monitor, checkedAt time.Time, held bool) bool {
	if held {
		return false
	}
	// Judged when the probe finished, not when it was claimed, so a window
	// that starts or ends during a slow probe is respected.
	inMaintenance, err := l.repo.InMaintenance(ctx, mon.EnvironmentID, checkedAt)
	if err != nil {
		// Unknown is not "no window": counting the failure could open an
		// outage and alert during planned maintenance. The next check decides.
		slog.Error("uptime: failed to check maintenance, failure not counted", "environmentId", mon.EnvironmentID, "error", err)
		return false
	}
	if inMaintenance {
		return false
	}
	if mon.LastDeploymentEnd != nil && l.cfg.DeploymentSettle > 0 &&
		checkedAt.Sub(*mon.LastDeploymentEnd) < l.cfg.DeploymentSettle {
		return false
	}
	if l.canaries != nil && !l.canaries.Healthy(ctx) {
		slog.Warn("uptime: canaries unreachable, failure not counted", "environmentId", mon.EnvironmentID)
		return false
	}
	return true
}

// requestPath is the path the refused request went to: the one after
// redirects when the prober knows it, else the configured health check.
func requestPath(res Result, environmentURL string) string {
	if res.Path != "" {
		return res.Path
	}
	return HealthCheckRequestPath(environmentURL)
}
