package scrape

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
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
	}
	removedUptime := false
	if !h.cfg.UptimeEnabled {
		// With the loop off nothing else would ever remove them.
		down, err := q.DeleteUptimeDownCheck(ctx, environmentID)
		if err != nil {
			return fmt.Errorf("remove uptime check: %w", err)
		}
		blocked, err := q.DeleteUptimeBlockedCheck(ctx, environmentID)
		if err != nil {
			return fmt.Errorf("remove uptime blocked check: %w", err)
		}
		if err := q.ResetUptimeBlockedStreak(ctx, environmentID); err != nil {
			return fmt.Errorf("reset uptime blocked streak: %w", err)
		}
		removedUptime = len(down)+len(blocked) > 0
	}
	res.status = string(checker.AggregateStatus(res.checks, res.decision.ignores))
	res.transition = statusTransitionFor(locked.Status, res.decision.oldChecks, res.checks, res.status)
	// Switching the loop off is not a recovery: unless the other checks
	// got better than they were, the timeline records the change but nobody
	// is notified. They may also have got worse at the same time (red from
	// an outage to yellow from a new warning), which is no recovery either.
	if removedUptime && res.transition != nil && !res.transition.degraded &&
		statusWeight[res.status] >= statusWeight[statusWithoutUptime(res.decision.oldChecks, res.decision.ignores)] {
		res.transition.silent = true
	}
	if res.transition != nil && !res.transition.silent &&
		quietAdvisoryChange(res.decision.oldChecks, res.checks, res.decision.ignores, res.transition.degraded) {
		// The weekly summary needs the package list. Without one the status
		// message is the only way to hear about these advisories.
		state, err := q.GetEnvironmentSbomState(ctx, environmentID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read sbom state: %w", err)
		}
		res.transition.silent = state.ComponentCount > 0
	}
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

// statusWithoutUptime is the status the stored checks give without the
// uptime loop's checks.
func statusWithoutUptime(rows []queries.EnvironmentCheck, ignores []string) string {
	checks := make([]checker.Check, 0, len(rows))
	for _, row := range rows {
		if strings.HasPrefix(row.CheckID, "uptime.") {
			continue
		}
		checks = append(checks, checker.Check{ID: row.CheckID, Level: checker.Status(row.Level)})
	}
	return string(checker.AggregateStatus(checks, ignores))
}
