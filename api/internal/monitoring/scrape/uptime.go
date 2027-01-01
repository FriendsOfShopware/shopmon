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
// down. Errors count as up, so a failed read never mutes a notice.
func (h *Service) uptimeDown(ctx context.Context, environmentID int32) bool {
	row, err := h.queries.GetEnvironmentUptime(ctx, environmentID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			slog.WarnContext(ctx, "failed to read uptime state", "environmentId", environmentID, "error", err)
		}
		return false
	}
	return row.Status == "down"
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
