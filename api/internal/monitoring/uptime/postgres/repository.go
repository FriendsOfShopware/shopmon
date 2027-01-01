// Package postgres implements the uptime repository on PostgreSQL.
package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/database"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/httputil"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/scrape"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	pool    *pgxpool.Pool
	queries *queries.Queries
}

var _ uptime.Repository = (*Repository)(nil)

func NewRepository(pool *pgxpool.Pool, q *queries.Queries) *Repository {
	return &Repository{pool: pool, queries: q}
}

func (r *Repository) EnsureMonitors(ctx context.Context, now time.Time, spread time.Duration) error {
	if err := r.queries.EnsureUptimeMonitors(ctx, queries.EnsureUptimeMonitorsParams{
		Now:           timestamp(now),
		SpreadSeconds: spread.Seconds(),
	}); err != nil {
		return fmt.Errorf("ensure uptime monitors: %w", err)
	}
	return nil
}

func (r *Repository) OldestDue(ctx context.Context) (*time.Time, error) {
	oldest, err := r.queries.GetOldestUptimeCheckDue(ctx)
	if err != nil {
		return nil, fmt.Errorf("get oldest uptime check: %w", err)
	}
	return database.TimePtr(oldest), nil
}

func (r *Repository) ClaimDue(ctx context.Context, now time.Time, interval time.Duration, limit int) ([]uptime.Monitor, error) {
	rows, err := r.queries.ClaimDueUptimeMonitors(ctx, queries.ClaimDueUptimeMonitorsParams{
		Now:             timestamp(now),
		BatchSize:       int32(limit), //nolint:gosec // bounded by MaxConcurrent
		IntervalSeconds: interval.Seconds(),
	})
	if err != nil {
		return nil, fmt.Errorf("claim due uptime monitors: %w", err)
	}
	monitors := make([]uptime.Monitor, 0, len(rows))
	for _, row := range rows {
		monitors = append(monitors, uptime.Monitor{
			EnvironmentID: row.EnvironmentID,
			URL:           row.Url,
			State: uptime.State{
				Status:    uptime.Status(row.Status),
				Failures:  row.ConsecutiveFailures,
				Successes: row.ConsecutiveSuccesses,
			},
			LastDeploymentEnd: database.TimePtr(row.LastDeploymentEnd),
			LastCheckedAt:     database.TimePtr(row.LastCheckedAt),
		})
	}
	return monitors, nil
}

func (r *Repository) InMaintenance(ctx context.Context, environmentID int32, at time.Time) (bool, error) {
	in, err := r.queries.IsUptimeInMaintenance(ctx, queries.IsUptimeInMaintenanceParams{EnvironmentID: environmentID, At: timestamp(at)})
	if err != nil {
		return false, fmt.Errorf("check uptime maintenance: %w", err)
	}
	return in, nil
}

func (r *Repository) Record(ctx context.Context, record uptime.CheckRecord) (result uptime.RecordResult, err error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return result, fmt.Errorf("begin uptime record: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()
	q := r.queries.WithTx(tx)

	res := record.Result
	var statusCode *int32
	if res.StatusCode > 0 {
		code := int32(res.StatusCode) //nolint:gosec // HTTP status codes fit
		statusCode = &code
	}
	latency := int32(min(res.Latency.Milliseconds(), 1<<31-1)) //nolint:gosec // clamped above
	var errText *string
	if res.Err != "" {
		errText = &res.Err
	}

	if record.GapSince != nil {
		if err = splitIncidentAtGap(ctx, q, record); err != nil {
			return result, err
		}
	}

	// Before refusals counted as blocked, 401, 403 and 429 opened outages.
	// Such an outage never closes on its own, because refusals are no
	// longer counted, so the first refusal after it closes the incident at
	// the last check before this one and leaves the state unknown. The
	// downtime until then stays: some of it may be real. No "back up" alert
	// goes out, because the shop was not seen recovering.
	refusalOutageCleared := false
	if record.Result.Blocked && record.State.Status == uptime.StatusDown {
		if refusalOutageCleared, err = closeRefusalOpenedIncident(ctx, q, record); err != nil {
			return result, err
		}
		if refusalOutageCleared {
			record.State = uptime.State{Status: uptime.StatusUnknown}
		}
	}

	blockedInARow, err := q.RecordUptimeCheck(ctx, queries.RecordUptimeCheckParams{
		Blocked:              record.Result.Blocked,
		Answered:             record.Result.StatusCode > 0,
		Status:               string(record.State.Status),
		ConsecutiveFailures:  record.State.Failures,
		ConsecutiveSuccesses: record.State.Successes,
		CheckedAt:            timestamp(record.CheckedAt),
		LastStatusCode:       statusCode,
		LastLatencyMs:        &latency,
		LastError:            errText,
		NextCheckAt:          database.TimestampFromPtr(record.NextCheckAt),
		EnvironmentID:        record.EnvironmentID,
	})
	if err != nil {
		return result, fmt.Errorf("record uptime check: %w", err)
	}

	if err = addToHistory(ctx, q, record); err != nil {
		return result, err
	}

	switch record.Transition {
	case uptime.TransitionDown:
		if _, err = q.OpenUptimeIncident(ctx, queries.OpenUptimeIncidentParams{
			EnvironmentID: record.EnvironmentID,
			StartedAt:     timestamp(record.CheckedAt),
			StatusCode:    statusCode,
			Error:         errText,
		}); err != nil {
			return result, fmt.Errorf("open uptime incident: %w", err)
		}
	case uptime.TransitionUp:
		if _, err = q.ResolveUptimeIncident(ctx, queries.ResolveUptimeIncidentParams{
			ResolvedAt:    timestamp(record.CheckedAt),
			EnvironmentID: record.EnvironmentID,
		}); err != nil {
			return result, fmt.Errorf("resolve uptime incident: %w", err)
		}
	}

	if err = syncStatus(ctx, q, record, blockedInARow >= uptime.BlockedThreshold, refusalOutageCleared); err != nil {
		return result, err
	}

	if result.Alerts, err = owedAlerts(ctx, q, record); err != nil {
		return result, err
	}

	if err = tx.Commit(ctx); err != nil {
		return result, fmt.Errorf("commit uptime record: %w", err)
	}
	return result, nil
}

func closeRefusalOpenedIncident(ctx context.Context, q *queries.Queries, record uptime.CheckRecord) (bool, error) {
	closeAt := record.CheckedAt
	state, err := q.GetEnvironmentUptime(ctx, record.EnvironmentID)
	if err != nil {
		return false, fmt.Errorf("load uptime state: %w", err)
	}
	if state.LastCheckedAt.Valid && state.LastCheckedAt.Time.Before(closeAt) {
		closeAt = state.LastCheckedAt.Time
	}
	closed, err := q.CloseRefusalOpenedUptimeIncident(ctx, queries.CloseRefusalOpenedUptimeIncidentParams{
		ResolvedAt:    timestamp(closeAt),
		EnvironmentID: record.EnvironmentID,
	})
	if err != nil {
		return false, fmt.Errorf("close refusal-opened uptime incident: %w", err)
	}
	for _, id := range closed {
		if err := q.AcquireLock(ctx, queries.AcquireLockParams{
			Key:     alertSentKey(uptime.Alert{IncidentID: id, Kind: uptime.AlertRecovered}),
			Expires: timestamp(time.Now().UTC().Add(alertSentTTL)),
		}); err != nil {
			return false, fmt.Errorf("suppress back-up alert: %w", err)
		}
	}
	return len(closed) > 0, nil
}

func blockedPath(record uptime.CheckRecord) string {
	if record.Path != "" {
		return record.Path
	}
	return uptime.HealthCheckPath
}

// syncStatus keeps the red uptime check and the environment status in step
// with the uptime state. It runs on every check, not only on transitions, so
// a scrape that raced a transition is corrected by the next check. Both
// statements are no-ops when nothing changed, so the status is only recounted
// when the check was added or removed.
func syncStatus(ctx context.Context, q *queries.Queries, record uptime.CheckRecord, blocked, refusalOutageCleared bool) error {
	// Lock the environment row before touching the check: the scrape decides
	// the status under the same lock, so neither writer works from the
	// other's stale checks.
	env, err := q.GetEnvironmentStatusInputs(ctx, record.EnvironmentID)
	if err != nil {
		return fmt.Errorf("load environment status: %w", err)
	}

	var changed []string
	if record.State.Status == uptime.StatusDown {
		params, merr := json.Marshal(map[string]any{"reason": record.Result.Err})
		if merr != nil {
			return fmt.Errorf("encode uptime check params: %w", merr)
		}
		changed, err = q.InsertUptimeDownCheck(ctx, queries.InsertUptimeDownCheckParams{
			EnvironmentID: record.EnvironmentID,
			Params:        params,
		})
	} else {
		changed, err = q.DeleteUptimeDownCheck(ctx, record.EnvironmentID)
	}
	if err != nil {
		return fmt.Errorf("update uptime check: %w", err)
	}

	// A shop that refuses the checks is yellow, not down: Shopmon cannot see
	// whether it is up. A down shop only shows the red check.
	var blockedChanged []string
	unblocked := false
	// Only a refusal writes or refreshes the warning; a timeout during the
	// streak leaves the refusal reason as it is.
	if blocked && record.Result.Blocked && record.State.Status != uptime.StatusDown {
		params, merr := json.Marshal(map[string]any{
			"reason":    record.Result.Err,
			"userAgent": httputil.UserAgentString(),
			"path":      blockedPath(record),
		})
		if merr != nil {
			return fmt.Errorf("encode uptime check params: %w", merr)
		}
		var rows []queries.InsertUptimeBlockedCheckRow
		rows, err = q.InsertUptimeBlockedCheck(ctx, queries.InsertUptimeBlockedCheckParams{
			EnvironmentID: record.EnvironmentID,
			Params:        params,
		})
		for _, row := range rows {
			if row.Inserted {
				blockedChanged = append(blockedChanged, row.CheckID)
			}
		}
	} else if record.State.Status == uptime.StatusDown || (record.Result.StatusCode > 0 && !record.Result.Blocked) {
		// Only a response that got through clears it. A timeout says
		// nothing about the block, and a blocked check below the threshold
		// leaves it as it is.
		blockedChanged, err = q.DeleteUptimeBlockedCheck(ctx, record.EnvironmentID)
		unblocked = len(blockedChanged) > 0 && record.State.Status != uptime.StatusDown
	}
	if err != nil {
		return fmt.Errorf("update uptime blocked check: %w", err)
	}
	changed = append(changed, blockedChanged...)

	// While down the status is recounted on every check, not only when the
	// check was added: an ignore toggled during the outage must take effect
	// without waiting for a scrape. Status events are still only written
	// when the status changes.
	if len(changed) == 0 && record.State.Status != uptime.StatusDown {
		return nil
	}

	var ignores []string
	if len(env.Ignores) > 0 {
		if err := json.Unmarshal(env.Ignores, &ignores); err != nil {
			return fmt.Errorf("decode environment ignores: %w", err)
		}
	}
	// Count the same checks as the scrape does, suppressed advisories included.
	ignores = append(ignores, scrape.SuppressedCheckIDs(ctx, q, record.EnvironmentID)...)
	rows, err := q.GetEnvironmentChecks(ctx, record.EnvironmentID)
	if err != nil {
		return fmt.Errorf("load environment checks: %w", err)
	}
	checks := make([]checker.Check, 0, len(rows))
	for _, row := range rows {
		checks = append(checks, checker.Check{ID: row.CheckID, Level: checker.Status(row.Level)})
	}
	newStatus := string(checker.AggregateStatus(checks, ignores))
	if newStatus == env.Status {
		return nil
	}

	if err := q.SetEnvironmentStatus(ctx, queries.SetEnvironmentStatusParams{Status: newStatus, ID: record.EnvironmentID}); err != nil {
		return fmt.Errorf("set environment status: %w", err)
	}
	reason := notify.StatusReason{
		Level:  uptimeReasonLevel(record.State.Status),
		Key:    reasonKey(record),
		Params: map[string]any{"reason": record.Result.Err},
		Source: checker.SourceUptime,
	}
	if blocked && record.State.Status != uptime.StatusDown {
		reason.Level = string(checker.StatusYellow)
		reason.Key = "check.uptime.blocked"
		reason.Params["userAgent"] = httputil.UserAgentString()
		reason.Params["path"] = blockedPath(record)
	} else if refusalOutageCleared {
		// Not a recovery either: the outage rested on refusals alone.
		reason.Level = string(checker.StatusGreen)
		reason.Key = "check.uptime.refusalCleared"
		reason.Params = map[string]any{}
	} else if unblocked {
		// The warning went away because a response got through, which may
		// still be an error below the failure threshold: not a recovery.
		reason.Level = string(checker.StatusGreen)
		reason.Key = "check.uptime.unblocked"
		reason.Params = map[string]any{}
	}
	reasons, err := json.Marshal([]notify.StatusReason{reason})
	if err != nil {
		return fmt.Errorf("encode status reasons: %w", err)
	}
	if err := q.InsertEnvironmentStatusEvent(ctx, queries.InsertEnvironmentStatusEventParams{
		EnvironmentID: record.EnvironmentID,
		OldStatus:     env.Status,
		NewStatus:     newStatus,
		Reasons:       reasons,
	}); err != nil {
		return fmt.Errorf("insert environment status event: %w", err)
	}
	return nil
}

func uptimeReasonLevel(status uptime.Status) string {
	if status == uptime.StatusDown {
		return string(checker.StatusRed)
	}
	return string(checker.StatusGreen)
}

// splitIncidentAtGap ends the open outage at the last check before a gap in
// checks and opens a new one at this check, so the unobserved time is not
// downtime. The shop stays down, so no alert is owed for either part: the
// back-up alert of the old part and the down alert of the new one are marked
// as sent.
func splitIncidentAtGap(ctx context.Context, q *queries.Queries, record uptime.CheckRecord) error {
	closed, err := q.CloseUptimeIncidentAt(ctx, queries.CloseUptimeIncidentAtParams{
		ResolvedAt:    timestamp(*record.GapSince),
		EnvironmentID: record.EnvironmentID,
	})
	if err != nil {
		return fmt.Errorf("close uptime incident: %w", err)
	}
	for _, old := range closed {
		if err := markAlertSent(ctx, q, old.ID, uptime.AlertRecovered); err != nil {
			return err
		}
		opened, err := q.OpenUptimeIncident(ctx, queries.OpenUptimeIncidentParams{
			EnvironmentID: record.EnvironmentID,
			StartedAt:     timestamp(record.CheckedAt),
			StatusCode:    old.StatusCode,
			Error:         old.Error,
		})
		if err != nil {
			return fmt.Errorf("reopen uptime incident: %w", err)
		}
		for _, id := range opened {
			if err := markAlertSent(ctx, q, id, uptime.AlertDown); err != nil {
				return err
			}
		}
	}
	return nil
}

func markAlertSent(ctx context.Context, q *queries.Queries, incidentID int32, kind uptime.AlertKind) error {
	if err := q.AcquireLock(ctx, queries.AcquireLockParams{
		Key:     alertSentKey(uptime.Alert{IncidentID: incidentID, Kind: kind}),
		Expires: timestamp(time.Now().UTC().Add(alertSentTTL)),
	}); err != nil {
		return fmt.Errorf("suppress %s alert: %w", kind, err)
	}
	return nil
}

func reasonKey(record uptime.CheckRecord) string {
	return uptimeReasonKey(record.State.Status)
}

func uptimeReasonKey(status uptime.Status) string {
	if status == uptime.StatusDown {
		return "check.uptime.down"
	}
	return "check.uptime.up"
}

func timestamp(t time.Time) pgtype.Timestamp {
	return pgtype.Timestamp{Time: t.UTC(), Valid: true}
}

const (
	// downAlertWindow is how long a "down" alert that could not be sent is
	// retried while the incident is open.
	downAlertWindow = 24 * time.Hour
	// recoveredAlertWindow is the same for "back up" alerts after recovery.
	recoveredAlertWindow = time.Hour
	// alertSentTTL keeps the sent marker past both windows.
	alertSentTTL = 48 * time.Hour
)

func alertSentKey(alert uptime.Alert) string {
	return fmt.Sprintf("uptime.alert-sent.%d.%s", alert.IncidentID, alert.Kind)
}

// owedAlerts lists the incident alerts not yet marked sent. A down alert is
// no longer owed once the incident is resolved: the recovery says it all.
func owedAlerts(ctx context.Context, q *queries.Queries, record uptime.CheckRecord) ([]uptime.Alert, error) {
	incidents, err := q.ListUptimeIncidentsForAlerts(ctx, queries.ListUptimeIncidentsForAlertsParams{
		EnvironmentID: record.EnvironmentID,
		OpenSince:     timestamp(record.CheckedAt.Add(-downAlertWindow)),
		ResolvedSince: timestamp(record.CheckedAt.Add(-recoveredAlertWindow)),
	})
	if err != nil {
		return nil, fmt.Errorf("list uptime incidents for alerts: %w", err)
	}
	var alerts []uptime.Alert
	for i, inc := range incidents {
		// A newer incident supersedes this one's recovery: sending "back up"
		// late would leave a destination thinking the shop is up while it is
		// down again.
		if inc.ResolvedAt.Valid && i < len(incidents)-1 {
			continue
		}
		alert := uptime.Alert{
			Kind:       uptime.AlertDown,
			IncidentID: inc.ID,
			StartedAt:  inc.StartedAt.Time,
			ResolvedAt: database.TimePtr(inc.ResolvedAt),
			Reason:     incidentReason(inc.Error, inc.StatusCode),
		}
		if alert.ResolvedAt != nil {
			alert.Kind = uptime.AlertRecovered
		}
		sent, err := q.IsLocked(ctx, alertSentKey(alert))
		if err != nil {
			return nil, fmt.Errorf("read uptime alert marker: %w", err)
		}
		if !sent {
			alerts = append(alerts, alert)
		}
	}
	return alerts, nil
}

func incidentReason(errText *string, statusCode *int32) string {
	switch {
	case errText != nil && *errText != "":
		return uptime.PublicReason(*errText)
	case statusCode != nil:
		return fmt.Sprintf("HTTP %d", *statusCode)
	}
	return uptime.ReasonRequestFailed
}

// MarkAlertSent records that an incident alert reached every channel.
func (r *Repository) MarkAlertSent(ctx context.Context, alert uptime.Alert) error {
	if err := r.queries.AcquireLock(ctx, queries.AcquireLockParams{
		Key:     alertSentKey(alert),
		Expires: timestamp(time.Now().UTC().Add(alertSentTTL)),
	}); err != nil {
		return fmt.Errorf("mark uptime alert sent: %w", err)
	}
	return nil
}

// addToHistory counts the check in its hour and its day. A conclusive check
// marks its hour as monitored, so the day's availability is measured against
// the time Shopmon actually watched.
func addToHistory(ctx context.Context, q *queries.Queries, record uptime.CheckRecord) error {
	var ok, failed, skipped, answered int32
	switch {
	case record.Result.OK:
		ok = 1
	case record.Skipped:
		skipped = 1
	default:
		failed = 1
	}
	// Any HTTP response has a latency worth showing, a 503 as much as a 200.
	var latency int32
	if record.Result.StatusCode > 0 && !record.Skipped {
		answered = 1
		latency = int32(min(record.Result.Latency.Milliseconds(), 1<<31-1)) //nolint:gosec // clamped above
	}
	checkedAt := timestamp(record.CheckedAt)
	if err := q.AddUptimeHourly(ctx, queries.AddUptimeHourlyParams{
		EnvironmentID: record.EnvironmentID,
		CheckedAt:     checkedAt,
		Ok:            ok,
		Failed:        failed,
		Skipped:       skipped,
		Answered:      answered,
		LatencyMs:     int64(latency),
		LatencyMaxMs:  latency,
	}); err != nil {
		return fmt.Errorf("add uptime hourly: %w", err)
	}
	var hourMask int32
	if ok+failed == 1 {
		hourMask = 1 << record.CheckedAt.UTC().Hour()
	}
	if err := q.AddUptimeDaily(ctx, queries.AddUptimeDailyParams{
		EnvironmentID: record.EnvironmentID,
		CheckedAt:     checkedAt,
		Ok:            ok,
		Failed:        failed,
		Skipped:       skipped,
		Answered:      answered,
		LatencyMs:     int64(latency),
		LatencyMaxMs:  latency,
		HourMask:      hourMask,
	}); err != nil {
		return fmt.Errorf("add uptime daily: %w", err)
	}
	return nil
}
