package scrape

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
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

func TestPersistCountsUptimeChecksUnderTheLock(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx := context.Background()
	seedStoreCatalog(t, pool)
	h.cfg.UptimeEnabled = true

	// The uptime loop added its check after the scrape read the old checks.
	_, err := pool.Exec(ctx, `INSERT INTO environment_check (environment_id, check_id, level, message, source)
		VALUES ($1, 'uptime.down', 'red', 'x', 'Uptime')`, env.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE environment SET status = 'red' WHERE id = $1`, env.ID)
	require.NoError(t, err)
	_, err = h.queries.InsertUptimeBlockedCheck(ctx, queries.InsertUptimeBlockedCheckParams{EnvironmentID: env.ID, Params: []byte(`{}`)})
	require.NoError(t, err)
	require.NoError(t, h.queries.EnsureUptimeMonitors(ctx, queries.EnsureUptimeMonitorsParams{Now: pgtype.Timestamp{Time: time.Now(), Valid: true}}))
	for range 3 {
		_, err = h.queries.RecordUptimeCheck(ctx, queries.RecordUptimeCheckParams{
			Status: "unknown", CheckedAt: pgtype.Timestamp{Time: time.Now(), Valid: true}, Blocked: true, Answered: true, EnvironmentID: env.ID,
		})
		require.NoError(t, err)
	}

	res := baseScrapeResult()
	res.decision = &statusDecision{}
	require.NoError(t, h.persistScrapeResult(ctx, env, res))
	assert.Nil(t, res.decision.transition, "no false recovery")
	detail, err := h.queries.GetEnvironmentByID(ctx, env.ID)
	require.NoError(t, err)
	assert.Equal(t, "red", detail.Status)

	// With the loop off the check is dropped and the status recovers.
	h.cfg.UptimeEnabled = false
	old, err := h.queries.GetEnvironmentChecks(ctx, env.ID)
	require.NoError(t, err)
	res = baseScrapeResult()
	res.decision = &statusDecision{oldChecks: old}
	require.NoError(t, h.persistScrapeResult(ctx, env, res))
	require.NotNil(t, res.decision.transition)
	assert.Equal(t, "red", res.decision.transition.oldStatus)
	assert.True(t, res.decision.transition.silent, "switching the loop off is not a recovery to notify")
	rows, err := h.queries.GetEnvironmentChecks(ctx, env.ID)
	require.NoError(t, err)
	for _, r := range rows {
		assert.NotEqual(t, "uptime.down", r.CheckID)
		assert.NotEqual(t, "uptime.blocked", r.CheckID, "nothing else would remove it while the loop is off")
	}
	state, err := h.queries.GetEnvironmentUptime(ctx, env.ID)
	require.NoError(t, err)
	assert.Zero(t, state.ConsecutiveBlocked, "a resumed loop must not report blocked without the warning")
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
	h, _, env := setupPersistTest(t)
	ctx := context.Background()

	// The issue is recorded but not marked as sent.
	h.handleTotalScrapeFailure(ctx, env, datasetAuth, errTimeout{}, map[string]bool{}, true)

	issues, err := h.queries.GetEnvironmentScrapeIssues(ctx, env.ID)
	require.NoError(t, err)
	require.Len(t, issues, 1)
	assert.False(t, issues[0].NotifiedAt.Valid, "the issue is kept for after the outage")
}

func TestPersistSendsNoRecoveryWhenTheLoopIsOffAndChecksGotWorse(t *testing.T) {
	h, pool, env := setupPersistTest(t)
	ctx := context.Background()
	seedStoreCatalog(t, pool)
	h.cfg.UptimeEnabled = true

	// Only the outage is red; everything else is green.
	_, err := h.queries.InsertUptimeDownCheck(ctx, queries.InsertUptimeDownCheckParams{
		EnvironmentID: env.ID,
		Params:        []byte(`{"reason":"x"}`),
	})
	require.NoError(t, err)
	res := baseScrapeResult()
	res.checks = res.checks[:1]
	res.decision = &statusDecision{}
	require.NoError(t, h.persistScrapeResult(ctx, env, res))
	detail, err := h.queries.GetEnvironmentByID(ctx, env.ID)
	require.NoError(t, err)
	require.Equal(t, "red", detail.Status)

	// The loop is switched off and a new warning shows up in the same scrape:
	// red to yellow, but nothing recovered.
	h.cfg.UptimeEnabled = false
	old, err := h.queries.GetEnvironmentChecks(ctx, env.ID)
	require.NoError(t, err)
	res = baseScrapeResult()
	res.decision = &statusDecision{oldChecks: old}
	require.NoError(t, h.persistScrapeResult(ctx, env, res))
	require.NotNil(t, res.decision.transition)
	assert.Equal(t, "yellow", res.decision.transition.newStatus)
	assert.True(t, res.decision.transition.silent)
}
