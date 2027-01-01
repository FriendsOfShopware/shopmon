package scrape

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
)

// aiBotsInterval is how often the AI bot check probes a storefront. Hosters
// rarely change their bot rules, and each run sends seven storefront
// requests, so once a day is plenty. A little under 24 hours keeps a daily
// scrape from missing the window by a few seconds.
const aiBotsInterval = 23 * time.Hour

func aiBotsLockKey(environmentID int32) string {
	return fmt.Sprintf("environment.aibots-checked.%d", environmentID)
}

// uptimeDown reports whether the uptime check currently holds the shop as
// down. Errors count as up, so a failed read never mutes a notice. With the
// uptime loop off, a row left at "down" would never change again, so it is
// ignored.
func (h *Service) uptimeDown(ctx context.Context, environmentID int32) bool {
	if !h.cfg.UptimeEnabled {
		return false
	}
	row, err := h.queries.GetEnvironmentUptime(ctx, environmentID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			slog.WarnContext(ctx, "failed to read uptime state", "environmentId", environmentID, "error", err)
		}
		return false
	}
	return row.Status == "down"
}

// decideStatus locks the environment row, adds the uptime loop's checks as
// stored right now and derives status and transition from them. The uptime
// loop takes the same lock before it changes its check or the status, so the
// two writers never act on each other's stale state.
func (h *Service) decideStatus(ctx context.Context, q *queries.Queries, environmentID int32, res *scrapeResult) error {
	locked, err := q.GetEnvironmentStatusInputs(ctx, environmentID)
	if err != nil {
		return fmt.Errorf("lock environment status: %w", err)
	}
	if h.cfg.UptimeEnabled {
		rows, err := q.GetEnvironmentChecks(ctx, environmentID)
		if err != nil {
			return fmt.Errorf("read uptime checks: %w", err)
		}
		res.checks = append(res.checks, carryOverChecks(rows, res.checks, []checker.UnavailableSource{checker.UptimeChecks})...)
	} else {
		// With the loop off nothing else would ever remove them.
		if _, err := q.DeleteUptimeDownCheck(ctx, environmentID); err != nil {
			return fmt.Errorf("remove uptime check: %w", err)
		}
		if _, err := q.DeleteUptimeBlockedCheck(ctx, environmentID); err != nil {
			return fmt.Errorf("remove uptime blocked check: %w", err)
		}
	}
	res.status = string(checker.AggregateStatus(res.checks, res.decision.ignores))
	res.transition = statusTransitionFor(locked.Status, res.decision.oldChecks, res.checks, res.status)
	res.decision.transition = res.transition
	return nil
}

func (h *Service) aiBotsCheckedRecently(ctx context.Context, environmentID int32) bool {
	locked, err := h.queries.IsLocked(ctx, aiBotsLockKey(environmentID))
	if err != nil {
		slog.WarnContext(ctx, "failed to read AI bot check marker", "environmentId", environmentID, "error", err)
		return false
	}
	return locked
}

func (h *Service) markAIBotsChecked(ctx context.Context, environmentID int32) {
	if err := h.queries.AcquireLock(ctx, queries.AcquireLockParams{
		Key:     aiBotsLockKey(environmentID),
		Expires: pgtype.Timestamp{Time: time.Now().UTC().Add(aiBotsInterval), Valid: true},
	}); err != nil {
		slog.WarnContext(ctx, "failed to record AI bot check", "environmentId", environmentID, "error", err)
	}
}
