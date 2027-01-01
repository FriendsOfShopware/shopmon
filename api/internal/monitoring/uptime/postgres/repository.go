// Package postgres implements the uptime repository on PostgreSQL.
package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/database"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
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
		})
	}
	return monitors, nil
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

	if err = q.RecordUptimeCheck(ctx, queries.RecordUptimeCheckParams{
		Status:               string(record.State.Status),
		ConsecutiveFailures:  record.State.Failures,
		ConsecutiveSuccesses: record.State.Successes,
		CheckedAt:            timestamp(record.CheckedAt),
		LastStatusCode:       statusCode,
		LastLatencyMs:        &latency,
		LastError:            errText,
		NextCheckAt:          database.TimestampFromPtr(record.NextCheckAt),
		EnvironmentID:        record.EnvironmentID,
	}); err != nil {
		return result, fmt.Errorf("record uptime check: %w", err)
	}

	switch record.Transition {
	case uptime.TransitionDown:
		var opened []int32
		opened, err = q.OpenUptimeIncident(ctx, queries.OpenUptimeIncidentParams{
			EnvironmentID: record.EnvironmentID,
			StartedAt:     timestamp(record.CheckedAt),
			StatusCode:    statusCode,
			Error:         errText,
		})
		if err != nil {
			return result, fmt.Errorf("open uptime incident: %w", err)
		}
		result.Opened = len(opened) > 0
	case uptime.TransitionUp:
		var started []pgtype.Timestamp
		started, err = q.ResolveUptimeIncident(ctx, queries.ResolveUptimeIncidentParams{
			ResolvedAt:    timestamp(record.CheckedAt),
			EnvironmentID: record.EnvironmentID,
		})
		if err != nil {
			return result, fmt.Errorf("resolve uptime incident: %w", err)
		}
		if len(started) > 0 {
			result.Resolved = true
			result.IncidentStartedAt = database.TimePtr(started[0])
		}
	}

	if err = syncStatus(ctx, q, record); err != nil {
		return result, err
	}

	if err = tx.Commit(ctx); err != nil {
		return result, fmt.Errorf("commit uptime record: %w", err)
	}
	return result, nil
}

// syncStatus keeps the red uptime check and the environment status in step
// with the uptime state. It runs on every check, not only on transitions, so
// a scrape that raced a transition is corrected by the next check. Both
// statements are no-ops when nothing changed, so the status is only recounted
// when the check was added or removed.
func syncStatus(ctx context.Context, q *queries.Queries, record uptime.CheckRecord) error {
	var changed []string
	var err error
	if record.State.Status == uptime.StatusDown {
		params, _ := json.Marshal(map[string]any{"reason": record.Result.Err})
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
	// While down the status is recounted on every check, not only when the
	// check was added: an ignore toggled during the outage must take effect
	// without waiting for a scrape. Status events are still only written
	// when the status changes.
	if len(changed) == 0 && record.State.Status != uptime.StatusDown {
		return nil
	}

	env, err := q.GetEnvironmentStatusInputs(ctx, record.EnvironmentID)
	if err != nil {
		return fmt.Errorf("load environment status: %w", err)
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
	reasons, _ := json.Marshal([]notify.StatusReason{{
		Level:  uptimeReasonLevel(record.State.Status),
		Key:    uptimeReasonKey(record.State.Status),
		Params: map[string]any{"reason": record.Result.Err},
		Source: checker.SourceUptime,
	}})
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

func uptimeReasonKey(status uptime.Status) string {
	if status == uptime.StatusDown {
		return "check.uptime.down"
	}
	return "check.uptime.up"
}

func timestamp(t time.Time) pgtype.Timestamp {
	return pgtype.Timestamp{Time: t.UTC(), Valid: true}
}
