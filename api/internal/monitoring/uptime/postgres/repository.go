// Package postgres implements the uptime repository on PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/database"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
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

func (r *Repository) Record(ctx context.Context, record uptime.CheckRecord) (err error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin uptime record: %w", err)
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
		return fmt.Errorf("record uptime check: %w", err)
	}

	switch record.Transition {
	case uptime.TransitionDown:
		if err = q.OpenUptimeIncident(ctx, queries.OpenUptimeIncidentParams{
			EnvironmentID: record.EnvironmentID,
			StartedAt:     timestamp(record.CheckedAt),
			StatusCode:    statusCode,
			Error:         errText,
		}); err != nil {
			return fmt.Errorf("open uptime incident: %w", err)
		}
	case uptime.TransitionUp:
		if err = q.ResolveUptimeIncident(ctx, queries.ResolveUptimeIncidentParams{
			ResolvedAt:    timestamp(record.CheckedAt),
			EnvironmentID: record.EnvironmentID,
		}); err != nil {
			return fmt.Errorf("resolve uptime incident: %w", err)
		}
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit uptime record: %w", err)
	}
	return nil
}

func timestamp(t time.Time) pgtype.Timestamp {
	return pgtype.Timestamp{Time: t.UTC(), Valid: true}
}
