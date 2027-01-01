// Package uptime checks every environment's API on a fixed interval from a
// loop inside the worker. Checks never go through the job queue: they are
// frequent, cheap and worthless a few minutes later, so retries and durable
// delivery would only add load. Each environment's state row is the only
// coordination point between worker replicas.
package uptime

import "time"

// Status is the persisted uptime state of one environment.
type Status string

const (
	StatusUnknown Status = "unknown"
	StatusUp      Status = "up"
	StatusDown    Status = "down"
)

// Transition says whether a check changed the status in a way that opens or
// closes an incident.
type Transition int

const (
	TransitionNone Transition = iota
	TransitionDown
	TransitionUp
)

// Rules hold the thresholds that keep single failed requests from opening
// incidents.
type Rules struct {
	// FailureThreshold is the number of failed checks in a row before an
	// environment counts as down.
	FailureThreshold int32
	// RecoveryThreshold is the number of successful checks in a row before a
	// down environment counts as up again.
	RecoveryThreshold int32
	// RecheckDelay is how soon a check is repeated while the status is about
	// to change, instead of waiting the full interval.
	RecheckDelay time.Duration
}

// DefaultRules are the thresholds from the uptime plan: down after three
// failures in a row, up after two successes, rechecks after 15 seconds.
// StaleAfter is how long after its last check a monitor counts as not
// watched any more, for example because the worker's checks were switched
// off. It is well above the longest interval (10 minutes, also the limit
// for UPTIME_INTERVAL) plus rechecks. An open outage
// does not grow over such a gap.
const StaleAfter = 30 * time.Minute

// Stale reports whether a monitor last checked at lastChecked is no longer
// watched at now.
func Stale(lastChecked, now time.Time) bool {
	return now.Sub(lastChecked) > StaleAfter
}

var DefaultRules = Rules{FailureThreshold: 3, RecoveryThreshold: 2, RecheckDelay: 15 * time.Second}

// State is the part of a monitor's row that a check result changes.
type State struct {
	Status    Status
	Failures  int32
	Successes int32
}

// Decision is the outcome of applying one check result to a state.
type Decision struct {
	State      State
	Transition Transition
	// Recheck asks for the next check after Rules.RecheckDelay instead of the
	// regular interval.
	Recheck bool
}

// Apply applies one conclusive check result to the current state.
func (r Rules) Apply(current State, ok bool) Decision {
	next := current
	if next.Status == "" {
		next.Status = StatusUnknown
	}

	if ok {
		next.Failures = 0
		next.Successes++
		switch {
		case next.Status == StatusDown && next.Successes >= r.RecoveryThreshold:
			next.Status = StatusUp
			return Decision{State: next, Transition: TransitionUp}
		case next.Status == StatusDown:
			return Decision{State: next, Recheck: true}
		default:
			// A first success needs no confirmation: there is no incident
			// to close and nothing is reported.
			next.Status = StatusUp
			return Decision{State: next}
		}
	}

	next.Successes = 0
	next.Failures++
	switch {
	case next.Status == StatusDown:
		return Decision{State: next}
	case next.Failures >= r.FailureThreshold:
		next.Status = StatusDown
		return Decision{State: next, Transition: TransitionDown}
	default:
		return Decision{State: next, Recheck: true}
	}
}
