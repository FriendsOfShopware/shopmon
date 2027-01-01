package uptime

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// IntervalChoices are the check intervals an environment can pick, in
// seconds. Nil keeps the worker default.
var IntervalChoices = []int{60, 120, 300, 600}

const (
	// MaxMaintenanceDuration bounds one window, so a forgotten window does
	// not silence a shop for months.
	MaxMaintenanceDuration = 7 * 24 * time.Hour
	// MaxMaintenanceLead is how far ahead a window can be planned.
	MaxMaintenanceLead = 365 * 24 * time.Hour
	// MaxUpcomingMaintenance bounds the windows that have not ended yet.
	MaxUpcomingMaintenance = 20
	// MaxMaintenanceReason is the longest reason, in characters.
	MaxMaintenanceReason = 200
)

var (
	ErrInvalidInterval         = errors.New("interval must be one of 60, 120, 300 or 600 seconds")
	ErrInvalidMaintenance      = errors.New("invalid maintenance window")
	ErrTooManyMaintenance      = fmt.Errorf("at most %d upcoming maintenance windows", MaxUpcomingMaintenance)
	ErrMaintenanceNotFound     = errors.New("maintenance window not found")
	errMaintenanceEndsBefore   = fmt.Errorf("%w: the end must be after the start", ErrInvalidMaintenance)
	errMaintenanceInPast       = fmt.Errorf("%w: the window has already ended", ErrInvalidMaintenance)
	errMaintenanceTooLong      = fmt.Errorf("%w: a window can last at most 7 days", ErrInvalidMaintenance)
	errMaintenanceTooFarAhead  = fmt.Errorf("%w: a window can start at most one year ahead", ErrInvalidMaintenance)
	errMaintenanceReasonLength = fmt.Errorf("%w: the reason can have at most %d characters", ErrInvalidMaintenance, MaxMaintenanceReason)
)

// ValidateInterval accepts nil (the default) or one of IntervalChoices.
func ValidateInterval(seconds *int) error {
	if seconds == nil || slices.Contains(IntervalChoices, *seconds) {
		return nil
	}
	return ErrInvalidInterval
}

// Maintenance is a planned window during which failed checks do not count.
type Maintenance struct {
	StartsAt time.Time
	EndsAt   time.Time
	Reason   *string
}

// Normalize checks a new window against now and trims its reason. An empty
// reason becomes nil.
func (m Maintenance) Normalize(now time.Time) (Maintenance, error) {
	m.StartsAt = m.StartsAt.UTC().Truncate(time.Minute)
	m.EndsAt = m.EndsAt.UTC().Truncate(time.Minute)
	switch {
	case !m.EndsAt.After(m.StartsAt):
		return m, errMaintenanceEndsBefore
	case !m.EndsAt.After(now):
		return m, errMaintenanceInPast
	case m.EndsAt.Sub(m.StartsAt) > MaxMaintenanceDuration:
		return m, errMaintenanceTooLong
	case m.StartsAt.Sub(now) > MaxMaintenanceLead:
		return m, errMaintenanceTooFarAhead
	}
	if m.Reason != nil {
		reason := strings.TrimSpace(*m.Reason)
		switch {
		case reason == "":
			m.Reason = nil
		case utf8.RuneCountInString(reason) > MaxMaintenanceReason:
			return m, errMaintenanceReasonLength
		default:
			m.Reason = &reason
		}
	}
	return m, nil
}
