package environment

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/database"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	uptimeHistoryDays  = 90
	uptimeHistoryHours = 24
	uptimeIncidentsMax = 100
)

// UptimeHistory returns the 90-day bar, the last 24 hours of latency and the
// incidents of an environment.
func (s *Service) UptimeHistory(ctx context.Context, userID string, environmentID int32) (*api.EnvironmentUptimeHistory, error) {
	environment, err := s.queries.GetEnvironmentByID(ctx, environmentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get environment: %w", err)
	}
	member, err := s.authorizer.IsMember(ctx, userID, environment.OrganizationID)
	if err != nil {
		return nil, fmt.Errorf("authorize organization membership: %w", err)
	}
	if !member {
		return nil, ErrNotAuthorized
	}

	now := time.Now().UTC()
	firstDay := startOfDay(now).AddDate(0, 0, -(uptimeHistoryDays - 1))
	firstHour := now.Truncate(time.Hour).Add(-(uptimeHistoryHours - 1) * time.Hour)

	days, err := s.queries.ListUptimeDaily(ctx, queries.ListUptimeDailyParams{
		EnvironmentID: environmentID,
		Since:         pgtype.Date{Time: firstDay, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("list uptime days: %w", err)
	}
	hours, err := s.queries.ListUptimeHourly(ctx, queries.ListUptimeHourlyParams{
		EnvironmentID: environmentID,
		Since:         pgtype.Timestamp{Time: firstHour, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("list uptime hours: %w", err)
	}
	incidents, err := s.queries.ListUptimeIncidents(ctx, queries.ListUptimeIncidentsParams{
		EnvironmentID: environmentID,
		Since:         pgtype.Timestamp{Time: firstDay, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("list uptime incidents: %w", err)
	}
	maintenance, err := s.queries.ListUptimeMaintenance(ctx, queries.ListUptimeMaintenanceParams{
		EnvironmentID: environmentID,
		Since:         pgtype.Timestamp{Time: now, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("list uptime maintenance: %w", err)
	}
	var intervalSeconds *int
	// While nobody checks (switched off here, or the worker's checks stopped
	// or were switched off), nothing closes an open outage, so it ends at
	// the last check instead of growing until now. The worker closes it at
	// that check too when checks resume.
	openUntil := now
	enabled := s.config.UptimeEnabled
	state, err := s.queries.GetEnvironmentUptime(ctx, environmentID)
	switch {
	case err == nil:
		intervalSeconds = int32PointerToInt(state.IntervalSeconds)
		if state.LastCheckedAt.Valid {
			last := state.LastCheckedAt.Time.UTC()
			if !enabled || uptime.Stale(last, now) {
				openUntil = minTime(last, now)
				enabled = false
			}
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, fmt.Errorf("get environment uptime: %w", err)
	}

	history := buildUptimeHistory(now, openUntil, days, hours, incidents)
	history.ServerTime = now
	history.Enabled = enabled
	history.IntervalSeconds = intervalSeconds
	defaultInterval := 5 * time.Minute
	if s.config != nil && s.config.UptimeInterval > 0 {
		defaultInterval = s.config.UptimeInterval
	}
	history.DefaultIntervalSeconds = int(defaultInterval / time.Second)
	history.IntervalChoices = uptime.IntervalChoices
	history.Maintenance = make([]api.UptimeMaintenance, 0, len(maintenance))
	for _, row := range maintenance {
		window := api.UptimeMaintenance{
			Id:            int(row.ID),
			StartsAt:      row.StartsAt.Time.UTC(),
			EndsAt:        row.EndsAt.Time.UTC(),
			Reason:        row.Reason,
			CreatedByName: row.CreatedByName,
		}
		if !window.StartsAt.After(now) && window.EndsAt.After(now) {
			history.InMaintenance = true
		}
		history.Maintenance = append(history.Maintenance, window)
	}
	return history, nil
}

// buildUptimeHistory turns the stored rows into the response. Downtime comes
// from incidents, not from failed checks: a failure only counts once three in
// a row agree, and rechecks would skew a plain ratio of checks. Open
// incidents run until openUntil.
func buildUptimeHistory(now, openUntil time.Time, dayRows []queries.ListUptimeDailyRow, hourRows []queries.ListUptimeHourlyRow, incidentRows []queries.ListUptimeIncidentsRow) *api.EnvironmentUptimeHistory {
	now = now.UTC()
	today := startOfDay(now)
	firstDay := today.AddDate(0, 0, -(uptimeHistoryDays - 1))

	byDay := make(map[time.Time]queries.ListUptimeDailyRow, len(dayRows))
	// Rollups are only written since history exists. Before the first one,
	// an outage's time counts as observed (it was, but nothing was rolled
	// up); after it, only hours with a conclusive check do.
	rollupsSince := now
	for _, row := range dayRows {
		if !row.Day.Valid {
			continue
		}
		day := startOfDay(row.Day.Time)
		byDay[day] = row
		if first := firstRollupHour(day, row.MonitoredHoursMask); first.Before(rollupsSince) {
			rollupsSince = first
		}
	}

	spans := make([]span, 0, len(incidentRows))
	incidents := make([]api.UptimeIncident, 0, min(len(incidentRows), uptimeIncidentsMax))
	for i, row := range incidentRows {
		started := row.StartedAt.Time.UTC()
		end := maxTime(openUntil.UTC(), started)
		resolved := database.TimePtr(row.ResolvedAt)
		if resolved != nil {
			end = resolved.UTC()
		}
		spans = append(spans, span{started, end})
		if i >= uptimeIncidentsMax {
			// Still counted as downtime, only not listed.
			continue
		}
		incidents = append(incidents, api.UptimeIncident{
			Id:              int(row.ID),
			StartedAt:       started,
			ResolvedAt:      resolved,
			DurationSeconds: int(max(end.Sub(started), 0) / time.Second),
			StatusCode:      int32PointerToInt(row.StatusCode),
			Error:           publicReason(row.Error),
		})
	}

	history := &api.EnvironmentUptimeHistory{
		Days:          make([]api.UptimeDay, 0, uptimeHistoryDays),
		Hours:         make([]api.UptimeHour, 0, uptimeHistoryHours),
		Incidents:     incidents,
		IncidentCount: len(incidentRows),
	}

	var monitored30, down30, monitored90, down90 time.Duration
	last30 := today.AddDate(0, 0, -29)
	for d := firstDay; !d.After(today); d = d.AddDate(0, 0, 1) {
		dayEnd := d.AddDate(0, 0, 1)
		if dayEnd.After(now) {
			dayEnd = now
		}
		row := byDay[d]
		checks := int(row.ChecksOk + row.ChecksFailed)
		// Time after the last check (checks switched off) and hours without
		// a conclusive check were never observed, so they are neither uptime
		// nor downtime, also while an outage was open.
		length, downtime := observedTime(d, minTime(dayEnd, openUntil.UTC()), row.MonitoredHoursMask, spans, rollupsSince)
		day := api.UptimeDay{
			Date:            d.Format(time.DateOnly),
			Checks:          checks,
			DowntimeSeconds: int(downtime / time.Second),
		}
		if length > 0 {
			availability := 1 - downtime.Seconds()/length.Seconds()
			day.Availability = &availability
			monitored90 += length
			down90 += downtime
			if !d.Before(last30) {
				monitored30 += length
				down30 += downtime
			}
		}
		history.Days = append(history.Days, day)
	}
	history.Availability30d = ratioUp(monitored30, down30)
	history.Availability90d = ratioUp(monitored90, down90)

	byHour := make(map[time.Time]queries.ListUptimeHourlyRow, len(hourRows))
	for _, row := range hourRows {
		byHour[row.Hour.Time.UTC().Truncate(time.Hour)] = row
	}
	firstHour := now.Truncate(time.Hour).Add(-(uptimeHistoryHours - 1) * time.Hour)
	for h := firstHour; !h.After(now); h = h.Add(time.Hour) {
		row := byHour[h]
		hour := api.UptimeHour{
			Hour:   h,
			Checks: int(row.ChecksOk + row.ChecksFailed),
			Failed: int(row.ChecksFailed),
		}
		if row.ChecksAnswered > 0 {
			avg := int(row.LatencySumMs / int64(row.ChecksAnswered))
			peak := int(row.LatencyMaxMs)
			hour.AvgLatencyMs = &avg
			hour.MaxLatencyMs = &peak
		}
		history.Hours = append(history.Hours, hour)
	}
	return history
}

// publicReason keeps stored errors that predate the public reasons from
// leaking a raw transport error, which can contain a URL with credentials.
func publicReason(reason *string) *string {
	if reason == nil {
		return nil
	}
	v := uptime.PublicReason(*reason)
	return &v
}

type span struct{ from, to time.Time }

// observedTime returns the part of [from, to) that was watched and the
// outage time within it. Watched are the hours with a conclusive check, and
// before rollupsSince (no rollups yet) the outage time itself. An hour with no
// conclusive check after that (checks paused, or every check skipped) counts
// as neither uptime nor downtime, even inside an open outage.
func observedTime(from, to time.Time, mask int32, spans []span, rollupsSince time.Time) (watched, down time.Duration) {
	for h := range 24 {
		hourStart := from.Add(time.Duration(h) * time.Hour)
		hourEnd := minTime(hourStart.Add(time.Hour), to)
		if !hourEnd.After(hourStart) {
			break
		}
		checked := mask&(1<<h) != 0
		legacy := hourStart.Before(rollupsSince)
		if !checked && !legacy {
			continue
		}
		var outage time.Duration
		for _, sp := range spans {
			a, b := maxTime(sp.from, hourStart), minTime(sp.to, hourEnd)
			if b.After(a) {
				outage += b.Sub(a)
			}
		}
		outage = min(outage, hourEnd.Sub(hourStart))
		down += outage
		if checked {
			watched += hourEnd.Sub(hourStart)
		} else {
			watched += outage
		}
	}
	return watched, down
}

// firstRollupHour is the first hour of a stored day with a conclusive check,
// or the start of the day when it only had skipped checks.
func firstRollupHour(day time.Time, mask int32) time.Time {
	if mask == 0 {
		return day
	}
	return day.Add(time.Duration(bits.TrailingZeros32(uint32(mask))) * time.Hour) //nolint:gosec // a bit mask, not a number
}

func ratioUp(monitored, down time.Duration) *float64 {
	if monitored <= 0 {
		return nil
	}
	v := 1 - down.Seconds()/monitored.Seconds()
	return &v
}

func startOfDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
