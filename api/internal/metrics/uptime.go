package metrics

import (
	"context"
	"time"
)

// Uptime transition values.
const (
	UptimeTransitionDown = "down"
	UptimeTransitionUp   = "up"
)

// RecordUptimeCheck increments shopmon.uptime.check.
// Allowed outcomes: ok, error, skipped.
func RecordUptimeCheck(ctx context.Context, outcome string) {
	mu.RLock()
	c := uptimeCheck
	mu.RUnlock()
	add(ctx, c, "outcome", NormalizeSitespeedOutcome(outcome))
}

// RecordUptimeTransition increments shopmon.uptime.transition.
func RecordUptimeTransition(ctx context.Context, transition string) {
	if transition != UptimeTransitionDown && transition != UptimeTransitionUp {
		transition = OutcomeUnknown
	}
	mu.RLock()
	c := uptimeTransition
	mu.RUnlock()
	add(ctx, c, "transition", transition)
}

// RecordUptimeLag sets shopmon.uptime.lag. Alert on it: above two minutes the
// worker is behind and uptime failures stop counting.
func RecordUptimeLag(ctx context.Context, lag time.Duration) {
	mu.RLock()
	g := uptimeLag
	mu.RUnlock()
	if g == nil {
		return
	}
	g.Record(ctx, lag.Seconds())
}
