package scrape

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
)

func TestCarryOverKeepsTheUptimeCheck(t *testing.T) {
	old := []queries.EnvironmentCheck{
		sourcedCheck("uptime.down", "red", checker.SourceUptime),
		sourcedCheck("shopware.env", "yellow", checker.SourceShopware),
	}
	now := []checker.Check{newCheck("shopware.env", "green")}

	carried := carryOverChecks(old, now, []checker.UnavailableSource{checker.UptimeChecks})
	require.Len(t, carried, 1)
	assert.Equal(t, "uptime.down", carried[0].ID)
	assert.Equal(t, checker.StatusRed, checker.AggregateStatus(append(now, carried...), nil))
}

func TestUptimeDownReadsTheUptimeState(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx := context.Background()
	h.cfg.UptimeEnabled = true

	assert.False(t, h.uptimeDown(ctx, env.ID), "no row yet")

	_, err := pool.Exec(ctx, `INSERT INTO environment_uptime (environment_id, status, next_check_at) VALUES ($1, 'up', NOW())`, env.ID)
	require.NoError(t, err)
	assert.False(t, h.uptimeDown(ctx, env.ID))

	_, err = pool.Exec(ctx, `UPDATE environment_uptime SET status = 'down' WHERE environment_id = $1`, env.ID)
	require.NoError(t, err)
	assert.True(t, h.uptimeDown(ctx, env.ID))

	h.cfg.UptimeEnabled = false
	assert.False(t, h.uptimeDown(ctx, env.ID), "a stale row counts for nothing once the loop is off")
}

func TestCurrentUptimeChecksReadsFresh(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx := context.Background()
	h.cfg.UptimeEnabled = true

	// oldChecks was read before the uptime loop added its check.
	_, err := pool.Exec(ctx, `INSERT INTO environment_check (environment_id, check_id, level, message, source)
		VALUES ($1, 'uptime.down', 'red', 'x', 'Uptime'), ($1, 'shopware.env', 'green', 'x', 'Shopware')`, env.ID)
	require.NoError(t, err)
	got := h.currentUptimeChecks(ctx, env.ID, nil)
	require.Len(t, got, 1)
	assert.Equal(t, "uptime.down", got[0].ID)

	h.cfg.UptimeEnabled = false
	assert.Empty(t, h.currentUptimeChecks(ctx, env.ID, nil))
}

func TestScrapePruningKeepsUptimeChecks(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx := context.Background()
	_, err := pool.Exec(ctx, `INSERT INTO environment_check (environment_id, check_id, level, message, source)
		VALUES ($1, 'uptime.down', 'red', 'x', 'Uptime'), ($1, 'shopware.env', 'green', 'x', 'Shopware')`, env.ID)
	require.NoError(t, err)

	require.NoError(t, h.queries.DeleteEnvironmentChecksNotIn(ctx, queries.DeleteEnvironmentChecksNotInParams{
		EnvironmentID: env.ID, Column2: []string{},
	}))
	rows, err := h.queries.GetEnvironmentChecks(ctx, env.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "uptime.down", rows[0].CheckID)
}

func TestAIBotsRunOncePerDay(t *testing.T) {
	h, _, env := setupPersistTest(t)
	ctx := context.Background()

	assert.False(t, h.aiBotsCheckedRecently(ctx, env.ID))
	h.markAIBotsChecked(ctx, env.ID)
	assert.True(t, h.aiBotsCheckedRecently(ctx, env.ID))
}

func TestTotalFailureStaysQuietWhileDown(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx := context.Background()

	// The issue is recorded but not marked as sent.
	h.handleTotalScrapeFailure(ctx, env, datasetAuth, errTimeout{}, map[string]bool{}, true)

	var notified bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT notified_at IS NOT NULL FROM environment_scrape_issue WHERE environment_id = $1`, env.ID).Scan(&notified))
	assert.False(t, notified, "the issue is kept for after the outage")
}
