package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
	"github.com/friendsofshopware/shopmon/api/internal/testutil/testdb"
)

var now = time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)

func setup(t *testing.T, environments int) (*Repository, *pgxpool.Pool, []int32) {
	t.Helper()
	pool := testdb.Setup(t)
	ctx := context.Background()
	_, err := pool.Exec(ctx, `INSERT INTO organization (id, name, slug, created_at) VALUES ('org-1','O','o',NOW())`)
	require.NoError(t, err)
	var shopID int32
	require.NoError(t, pool.QueryRow(ctx,
		`INSERT INTO shop (organization_id,name,created_at,updated_at) VALUES ('org-1','S',NOW(),NOW()) RETURNING id`).Scan(&shopID))
	ids := make([]int32, 0, environments)
	for range environments {
		var id int32
		require.NoError(t, pool.QueryRow(ctx, `
			INSERT INTO environment (organization_id, shop_id, name, url, client_id, client_secret,
			                         shopware_version, environment_token, created_at)
			VALUES ('org-1', $1, 'E', 'https://e.example', 'c', 's', '6.6', 't', NOW()) RETURNING id`, shopID).Scan(&id))
		ids = append(ids, id)
	}
	return NewRepository(pool, queries.New(pool)), pool, ids
}

func TestEnsureSpreadsFirstChecksAndIsIdempotent(t *testing.T) {
	repo, pool, ids := setup(t, 20)
	ctx := context.Background()

	require.NoError(t, repo.EnsureMonitors(ctx, now, 5*time.Minute))
	require.NoError(t, repo.EnsureMonitors(ctx, now.Add(time.Hour), 5*time.Minute))

	var count int
	var minAt, maxAt time.Time
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT count(*), min(next_check_at), max(next_check_at) FROM environment_uptime`).Scan(&count, &minAt, &maxAt))
	assert.Equal(t, len(ids), count)
	assert.False(t, minAt.Before(now))
	assert.True(t, maxAt.Before(now.Add(5*time.Minute+time.Second)), "the second call did not reschedule")

	oldest, err := repo.OldestDue(ctx)
	require.NoError(t, err)
	require.NotNil(t, oldest)
	assert.True(t, oldest.Equal(minAt))
}

func TestClaimDueSkipsClaimedRows(t *testing.T) {
	repo, pool, ids := setup(t, 3)
	ctx := context.Background()
	require.NoError(t, repo.EnsureMonitors(ctx, now.Add(-time.Hour), 0))

	first, err := repo.ClaimDue(ctx, now, 5*time.Minute, 2)
	require.NoError(t, err)
	require.Len(t, first, 2)
	assert.Equal(t, "https://e.example", first[0].URL)
	assert.Equal(t, uptime.StatusUnknown, first[0].State.Status)

	second, err := repo.ClaimDue(ctx, now, 5*time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, second, 1, "rows claimed before are no longer due")
	claimed := map[int32]bool{first[0].EnvironmentID: true, first[1].EnvironmentID: true, second[0].EnvironmentID: true}
	assert.Len(t, claimed, len(ids))

	var next time.Time
	require.NoError(t, pool.QueryRow(ctx, `SELECT next_check_at FROM environment_uptime WHERE environment_id = $1`, ids[0]).Scan(&next))
	assert.True(t, next.Equal(now.Add(5*time.Minute)))

	none, err := repo.ClaimDue(ctx, now, 5*time.Minute, 10)
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestClaimDueReturnsLastDeployment(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	end := now.Add(-time.Minute)
	var deploymentID int32
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO deployment (environment_id, name, command, return_code, start_date, end_date, execution_time, created_at)
		VALUES ($1, 'd', 'c', 0, $2, $3, 1, NOW()) RETURNING id`, ids[0], end.Add(-time.Minute), end).Scan(&deploymentID))
	_, err := pool.Exec(ctx, `UPDATE environment SET active_deployment_id = $1 WHERE id = $2`, deploymentID, ids[0])
	require.NoError(t, err)
	require.NoError(t, repo.EnsureMonitors(ctx, now.Add(-time.Hour), 0))

	monitors, err := repo.ClaimDue(ctx, now, 5*time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, monitors, 1)
	require.NotNil(t, monitors[0].LastDeploymentEnd)
	assert.True(t, monitors[0].LastDeploymentEnd.Equal(end))
}

func TestRecordOpensAndResolvesOneIncident(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))

	down := uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, Transition: uptime.TransitionDown,
		State:  uptime.State{Status: uptime.StatusDown, Failures: 3},
		Result: uptime.Result{StatusCode: 503, Latency: 120 * time.Millisecond, Err: "HTTP 503"},
	}
	require.NoError(t, record(repo, ctx, down))
	// A second worker seeing the same third failure must not open another.
	require.NoError(t, record(repo, ctx, down))

	var status, lastErr string
	var code, latency int32
	var changed time.Time
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT status, last_error, last_status_code, last_latency_ms, status_changed_at
		FROM environment_uptime WHERE environment_id = $1`, env).Scan(&status, &lastErr, &code, &latency, &changed))
	assert.Equal(t, "down", status)
	assert.Equal(t, "HTTP 503", lastErr)
	assert.Equal(t, int32(503), code)
	assert.Equal(t, int32(120), latency)
	assert.True(t, changed.Equal(now))

	var open int
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT count(*) FROM environment_uptime_incident WHERE environment_id = $1 AND resolved_at IS NULL`, env).Scan(&open))
	assert.Equal(t, 1, open)

	up := uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(10 * time.Minute), Transition: uptime.TransitionUp,
		State:  uptime.State{Status: uptime.StatusUp, Successes: 2},
		Result: uptime.Result{OK: true, StatusCode: 200},
	}
	require.NoError(t, record(repo, ctx, up))
	var resolved time.Time
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT resolved_at FROM environment_uptime_incident WHERE environment_id = $1`, env).Scan(&resolved))
	assert.True(t, resolved.Equal(now.Add(10*time.Minute)))
	var errNull *string
	require.NoError(t, pool.QueryRow(ctx, `SELECT last_error FROM environment_uptime WHERE environment_id = $1`, env).Scan(&errNull))
	assert.Nil(t, errNull)
}

func TestRecordOnlyPullsNextCheckForward(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now.Add(-time.Hour), 0))
	_, err := repo.ClaimDue(ctx, now, 5*time.Minute, 1)
	require.NoError(t, err)

	recheck := now.Add(15 * time.Second)
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, NextCheckAt: &recheck,
		State: uptime.State{Status: uptime.StatusUp, Failures: 1}, Result: uptime.Result{Err: "timeout"},
	}))
	var next time.Time
	require.NoError(t, pool.QueryRow(ctx, `SELECT next_check_at FROM environment_uptime WHERE environment_id = $1`, env).Scan(&next))
	assert.True(t, next.Equal(recheck))

	later := now.Add(time.Hour)
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, NextCheckAt: &later,
		State: uptime.State{Status: uptime.StatusUp}, Result: uptime.Result{OK: true},
	}))
	require.NoError(t, pool.QueryRow(ctx, `SELECT next_check_at FROM environment_uptime WHERE environment_id = $1`, env).Scan(&next))
	assert.True(t, next.Equal(recheck), "a later time never pushes the schedule back")

	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now,
		State: uptime.State{Status: uptime.StatusUp}, Result: uptime.Result{OK: true},
	}))
	require.NoError(t, pool.QueryRow(ctx, `SELECT next_check_at FROM environment_uptime WHERE environment_id = $1`, env).Scan(&next))
	assert.True(t, next.Equal(recheck))
}

func TestEnvironmentDeleteCascades(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: ids[0], CheckedAt: now, Transition: uptime.TransitionDown,
		State: uptime.State{Status: uptime.StatusDown, Failures: 3}, Result: uptime.Result{Err: "timeout"},
	}))
	_, err := pool.Exec(ctx, `DELETE FROM environment WHERE id = $1`, ids[0])
	require.NoError(t, err)
	var n int
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT (SELECT count(*) FROM environment_uptime) + (SELECT count(*) FROM environment_uptime_incident)`).Scan(&n))
	assert.Zero(t, n)
}

func record(repo *Repository, ctx context.Context, r uptime.CheckRecord) error {
	_, err := repo.Record(ctx, r)
	return err
}

func environmentStatus(t *testing.T, pool *pgxpool.Pool, env int32) string {
	t.Helper()
	var status string
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT status FROM environment WHERE id = $1`, env).Scan(&status))
	return status
}

func TestRecordTurnsStatusRedWhileDown(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	// A yellow finding from the scrape must come back once the shop is up.
	_, err := pool.Exec(ctx, `UPDATE environment SET status = 'yellow' WHERE id = $1`, env)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO environment_check (environment_id, check_id, level, message, source)
		VALUES ($1, 'aibots.blocked', 'yellow', 'x', 'Hosting')`, env)
	require.NoError(t, err)

	down := uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, Transition: uptime.TransitionDown,
		State: uptime.State{Status: uptime.StatusDown, Failures: 3}, Result: uptime.Result{Err: "timeout"},
	}
	require.NoError(t, record(repo, ctx, down))
	assert.Equal(t, "red", environmentStatus(t, pool, env))

	var key, source string
	var params map[string]any
	require.NoError(t, pool.QueryRow(ctx, `SELECT message_key, source, params FROM environment_check
		WHERE environment_id = $1 AND check_id = 'uptime.down'`, env).Scan(&key, &source, &params))
	assert.Equal(t, "check.uptime.down", key)
	assert.Equal(t, "Uptime", source)
	assert.Equal(t, "timeout", params["reason"])

	// Later checks while down change nothing and record no new status event.
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(5 * time.Minute),
		State: uptime.State{Status: uptime.StatusDown, Failures: 4}, Result: uptime.Result{Err: "timeout"},
	}))
	var events int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM environment_status_event WHERE environment_id = $1`, env).Scan(&events))
	assert.Equal(t, 1, events)

	start := now
	result, err := repo.Record(ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(20 * time.Minute), Transition: uptime.TransitionUp,
		State: uptime.State{Status: uptime.StatusUp, Successes: 2}, Result: uptime.Result{OK: true, StatusCode: 200},
	})
	require.NoError(t, err)
	require.NotNil(t, result.IncidentStartedAt)
	assert.True(t, result.IncidentStartedAt.Equal(start))
	assert.Equal(t, "yellow", environmentStatus(t, pool, env), "the scrape's finding is back in charge")

	var oldStatus, newStatus string
	require.NoError(t, pool.QueryRow(ctx, `SELECT old_status, new_status FROM environment_status_event
		WHERE environment_id = $1 ORDER BY id DESC LIMIT 1`, env).Scan(&oldStatus, &newStatus))
	assert.Equal(t, "red", oldStatus)
	assert.Equal(t, "yellow", newStatus)
}

func TestRecordHealsStatusAfterARacingScrape(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	// A scrape that ran on stale state left the red check behind.
	_, err := pool.Exec(ctx, `UPDATE environment SET status = 'red' WHERE id = $1`, env)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO environment_check (environment_id, check_id, level, message, source)
		VALUES ($1, 'uptime.down', 'red', 'x', 'Uptime')`, env)
	require.NoError(t, err)

	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now,
		State: uptime.State{Status: uptime.StatusUp, Successes: 5}, Result: uptime.Result{OK: true},
	}))
	assert.Equal(t, "green", environmentStatus(t, pool, env))
}

func TestRecordRespectsIgnoredUptimeCheck(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	_, err := pool.Exec(ctx, `UPDATE environment SET ignores = '["uptime.down"]' WHERE id = $1`, env)
	require.NoError(t, err)

	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, Transition: uptime.TransitionDown,
		State: uptime.State{Status: uptime.StatusDown, Failures: 3}, Result: uptime.Result{Err: "timeout"},
	}))
	assert.Equal(t, "green", environmentStatus(t, pool, env))
}
