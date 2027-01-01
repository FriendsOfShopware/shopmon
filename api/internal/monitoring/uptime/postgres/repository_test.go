package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"math/bits"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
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

func TestClaimDueUsesTheEnvironmentsIntervalAndMaintenance(t *testing.T) {
	repo, pool, ids := setup(t, 2)
	ctx := context.Background()
	require.NoError(t, repo.EnsureMonitors(ctx, now.Add(-time.Hour), 0))
	q := queries.New(pool)
	fast := int32(60)
	rows, err := q.SetUptimeInterval(ctx, queries.SetUptimeIntervalParams{
		IntervalSeconds: &fast, Now: timestamp(now), DefaultIntervalSeconds: 300, EnvironmentID: ids[0],
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), rows)
	_, err = q.CreateUptimeMaintenance(ctx, queries.CreateUptimeMaintenanceParams{
		EnvironmentID: ids[1], StartsAt: timestamp(now.Add(-time.Minute)), EndsAt: timestamp(now.Add(time.Hour)),
	})
	require.NoError(t, err)

	monitors, err := repo.ClaimDue(ctx, now, 5*time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, monitors, 2)
	in, err := repo.InMaintenance(ctx, ids[0], now)
	require.NoError(t, err)
	assert.False(t, in)
	in, err = repo.InMaintenance(ctx, ids[1], now)
	require.NoError(t, err)
	assert.True(t, in)
	in, err = repo.InMaintenance(ctx, ids[1], now.Add(time.Hour))
	require.NoError(t, err)
	assert.False(t, in, "the window has ended by then")

	assert.True(t, nextCheck(t, q, ids[0]).Equal(now.Add(time.Minute)))
	assert.True(t, nextCheck(t, q, ids[1]).Equal(now.Add(5*time.Minute)))
}

func TestSetUptimeIntervalPullsTheNextCheckForward(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	require.NoError(t, repo.EnsureMonitors(ctx, now.Add(-time.Hour), 0))
	// A claim with a 10-minute interval puts the next check far out.
	_, err := repo.ClaimDue(ctx, now, 10*time.Minute, 1)
	require.NoError(t, err)

	q := queries.New(pool)
	fast := int32(60)
	_, err = q.SetUptimeInterval(ctx, queries.SetUptimeIntervalParams{
		IntervalSeconds: &fast, Now: timestamp(now), DefaultIntervalSeconds: 300, EnvironmentID: ids[0],
	})
	require.NoError(t, err)
	assert.True(t, nextCheck(t, q, ids[0]).Equal(now.Add(time.Minute)))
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

func TestRecordAddsEachCheckToItsHourAndDay(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now.Add(-time.Hour), 0))

	hour := now.Truncate(time.Hour)
	up := uptime.State{Status: uptime.StatusUp}
	for _, rec := range []uptime.CheckRecord{
		{CheckedAt: hour.Add(time.Minute), State: up, Result: uptime.Result{OK: true, StatusCode: 200, Latency: 120 * time.Millisecond}},
		{CheckedAt: hour.Add(6 * time.Minute), State: up, Result: uptime.Result{OK: true, StatusCode: 200, Latency: 300 * time.Millisecond}},
		{CheckedAt: hour.Add(11 * time.Minute), State: up, Result: uptime.Result{Err: "timeout", Latency: 10 * time.Second}},
		{CheckedAt: hour.Add(13 * time.Minute), State: up, Result: uptime.Result{Err: "HTTP 503", StatusCode: 503, Latency: 480 * time.Millisecond}},
		{CheckedAt: hour.Add(16 * time.Minute), State: up, Result: uptime.Result{Err: "timeout"}, Skipped: true},
		{CheckedAt: hour.Add(61 * time.Minute), State: up, Result: uptime.Result{OK: true, StatusCode: 200, Latency: 90 * time.Millisecond}},
	} {
		rec.EnvironmentID = env
		require.NoError(t, record(repo, ctx, rec))
	}

	q := queries.New(pool)
	hours, err := q.ListUptimeHourly(ctx, queries.ListUptimeHourlyParams{EnvironmentID: env, Since: timestamp(hour)})
	require.NoError(t, err)
	require.Len(t, hours, 2)
	assert.Equal(t, int32(2), hours[0].ChecksOk)
	assert.Equal(t, int32(2), hours[0].ChecksFailed)
	assert.Equal(t, int32(1), hours[0].ChecksSkipped)
	assert.Equal(t, int32(3), hours[0].ChecksAnswered, "a 503 answered, a timeout did not")
	assert.Equal(t, int64(900), hours[0].LatencySumMs)
	assert.Equal(t, int32(480), hours[0].LatencyMaxMs)
	assert.Equal(t, int32(1), hours[1].ChecksOk)

	days, err := q.ListUptimeDaily(ctx, queries.ListUptimeDailyParams{EnvironmentID: env, Since: pgtype.Date{Time: hour.AddDate(0, 0, -1), Valid: true}})
	require.NoError(t, err)
	var ok, failed, skipped int32
	var monitored int
	for _, d := range days {
		ok += d.ChecksOk
		failed += d.ChecksFailed
		skipped += d.ChecksSkipped
		monitored += bits.OnesCount32(uint32(d.MonitoredHoursMask))
	}
	assert.Equal(t, [3]int32{3, 2, 1}, [3]int32{ok, failed, skipped})
	assert.Equal(t, 2, monitored, "each hour with a conclusive check counts once")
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
	row, err := queries.New(pool).GetEnvironmentByID(context.Background(), env)
	require.NoError(t, err)
	return row.Status
}

func statusEvents(t *testing.T, pool *pgxpool.Pool, env int32) []queries.EnvironmentStatusEvent {
	t.Helper()
	events, err := queries.New(pool).ListEnvironmentStatusEvents(context.Background(), env)
	require.NoError(t, err)
	return events
}

func hasCheck(t *testing.T, pool *pgxpool.Pool, env int32, id string) bool {
	t.Helper()
	checks, err := queries.New(pool).GetEnvironmentChecks(context.Background(), env)
	require.NoError(t, err)
	for _, c := range checks {
		if c.CheckID == id {
			return true
		}
	}
	return false
}

// lastReasonKey is the message key of the newest status event's first reason.
func lastReasonKey(t *testing.T, pool *pgxpool.Pool, env int32) string {
	t.Helper()
	events := statusEvents(t, pool, env)
	require.NotEmpty(t, events)
	newest := events[0]
	for _, e := range events {
		if e.ID > newest.ID {
			newest = e
		}
	}
	var reasons []struct {
		MessageKey string `json:"messageKey"`
	}
	require.NoError(t, json.Unmarshal(newest.Reasons, &reasons))
	require.NotEmpty(t, reasons)
	return reasons[0].MessageKey
}

func checkParams(t *testing.T, pool *pgxpool.Pool, env int32, id string) map[string]any {
	t.Helper()
	checks, err := queries.New(pool).GetEnvironmentChecks(context.Background(), env)
	require.NoError(t, err)
	for _, c := range checks {
		if c.CheckID == id {
			var params map[string]any
			require.NoError(t, json.Unmarshal(c.Params, &params))
			return params
		}
	}
	t.Fatalf("check %s missing", id)
	return nil
}

// flagBlocked records enough refused checks to add the blocked warning.
func flagBlocked(t *testing.T, repo *Repository, env int32, code int, path string) {
	t.Helper()
	for range uptime.BlockedThreshold {
		require.NoError(t, record(repo, context.Background(), uptime.CheckRecord{
			EnvironmentID: env, CheckedAt: now, State: uptime.State{Status: uptime.StatusUp}, Skipped: true, Path: path,
			Result: uptime.Result{Err: fmt.Sprintf("HTTP %d", code), StatusCode: code, Blocked: true},
		}))
	}
}

func TestRecordKeepsTheBlockedWarningThroughInconclusiveChecks(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	require.NoError(t, queries.New(pool).SetEnvironmentStatus(ctx, queries.SetEnvironmentStatusParams{Status: "green", ID: env}))
	flagBlocked(t, repo, env, 403, "/store/api/_info/health-check")
	assert.Equal(t, "/store/api/_info/health-check", checkParams(t, pool, env, "uptime.blocked")["path"], "the shop's real request path")

	up := uptime.State{Status: uptime.StatusUp}
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, State: up, Skipped: true, Result: uptime.Result{Err: "timeout"},
	}))
	assert.True(t, hasCheck(t, pool, env, "uptime.blocked"), "a timeout does not show the block is gone")
	state, err := queries.New(pool).GetEnvironmentUptime(ctx, env)
	require.NoError(t, err)
	assert.Equal(t, int32(uptime.BlockedThreshold), state.ConsecutiveBlocked)

	// A different refusal refreshes the message without a new warning.
	events := len(statusEvents(t, pool, env))
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, State: up, Skipped: true,
		Result: uptime.Result{Err: "HTTP 429", StatusCode: 429, Blocked: true},
	}))
	assert.Equal(t, "HTTP 429", checkParams(t, pool, env, "uptime.blocked")["reason"])
	assert.Len(t, statusEvents(t, pool, env), events)

	// A 503 got through: the block is gone, but that is no recovery.
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, State: uptime.State{Status: uptime.StatusUp, Failures: 1},
		Result: uptime.Result{Err: "HTTP 503", StatusCode: 503},
	}))
	assert.False(t, hasCheck(t, pool, env, "uptime.blocked"))
	assert.Equal(t, "check.uptime.unblocked", lastReasonKey(t, pool, env))
}

func TestRecordKeepsTheOutageReasonWhenRefusedWhileDown(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	down := uptime.State{Status: uptime.StatusDown, Failures: 3}
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, State: down, Transition: uptime.TransitionDown,
		Result: uptime.Result{Err: "HTTP 503", StatusCode: 503},
	}))
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(time.Minute), State: down, Skipped: true,
		Result: uptime.Result{Err: "HTTP 403", StatusCode: 403, Blocked: true},
	}))
	state, err := queries.New(pool).GetEnvironmentUptime(ctx, env)
	require.NoError(t, err)
	require.NotNil(t, state.LastError)
	assert.Equal(t, "HTTP 503", *state.LastError)
	require.NotNil(t, state.LastStatusCode)
	assert.Equal(t, int32(503), *state.LastStatusCode)
}

func TestRecordClosesAnOutageThatARefusalOpened(t *testing.T) {
	// Before refusals counted as blocked, three 403s opened an outage.
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	q := queries.New(pool)
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	require.NoError(t, q.SetEnvironmentStatus(ctx, queries.SetEnvironmentStatusParams{Status: "green", ID: env}))
	down := uptime.State{Status: uptime.StatusDown, Failures: 3}
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, State: down, Transition: uptime.TransitionDown,
		Result: uptime.Result{Err: "HTTP 403", StatusCode: 403},
	}))
	assert.Equal(t, "red", environmentStatus(t, pool, env))

	result, err := repo.Record(ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(10 * time.Minute), State: down, Skipped: true,
		Result: uptime.Result{Err: "HTTP 403", StatusCode: 403, Blocked: true},
	})
	require.NoError(t, err)
	assert.Empty(t, result.Alerts, "the shop was not seen recovering, so no back-up alert")

	incidents, err := q.ListUptimeIncidents(ctx, queries.ListUptimeIncidentsParams{
		EnvironmentID: env, Since: pgtype.Timestamp{Time: now.Add(-time.Hour), Valid: true},
	})
	require.NoError(t, err)
	require.Len(t, incidents, 1, "downtime already recorded stays, some of it may be real")
	require.True(t, incidents[0].ResolvedAt.Valid)
	assert.True(t, incidents[0].ResolvedAt.Time.Equal(now), "closed at the last check before the refusal")
	state, err := q.GetEnvironmentUptime(ctx, env)
	require.NoError(t, err)
	assert.Equal(t, string(uptime.StatusUnknown), state.Status)
	assert.False(t, hasCheck(t, pool, env, "uptime.down"))
	assert.Equal(t, "green", environmentStatus(t, pool, env))
	assert.Equal(t, "check.uptime.refusalCleared", lastReasonKey(t, pool, env))
}

func TestRecordKeepsTheRefusalReasonThroughATimeout(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	q := queries.New(pool)
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	flagBlocked(t, repo, env, 403, "")
	before := checkParams(t, pool, env, "uptime.blocked")

	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(time.Minute), State: uptime.State{Status: uptime.StatusUp}, Skipped: true,
		Result: uptime.Result{Err: "timeout"},
	}))
	assert.Equal(t, before, checkParams(t, pool, env, "uptime.blocked"), "a timeout is not a refusal")
	state, err := q.GetEnvironmentUptime(ctx, env)
	require.NoError(t, err)
	require.NotNil(t, state.LastError)
	assert.Equal(t, "HTTP 403", *state.LastError)
}

func TestRecordUsesTheTimeoutWhenTimeoutsOpenAnOutage(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	flagBlocked(t, repo, env, 403, "")

	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(time.Minute),
		State: uptime.State{Status: uptime.StatusDown, Failures: 3}, Transition: uptime.TransitionDown,
		Result: uptime.Result{Err: "timeout"},
	}))
	state, err := queries.New(pool).GetEnvironmentUptime(ctx, env)
	require.NoError(t, err)
	require.NotNil(t, state.LastError)
	assert.Equal(t, "timeout", *state.LastError, "the outage's reason, not the old refusal")
	assert.Nil(t, state.LastStatusCode)
}

func TestRecordShowsTheOutageReasonWhenRefusedAfterOneSuccess(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, State: uptime.State{Status: uptime.StatusDown, Failures: 3}, Transition: uptime.TransitionDown,
		Result: uptime.Result{Err: "HTTP 503", StatusCode: 503},
	}))
	// One success is not a recovery yet.
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(time.Minute), State: uptime.State{Status: uptime.StatusDown, Successes: 1},
		Result: uptime.Result{OK: true, StatusCode: 200},
	}))
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(2 * time.Minute), State: uptime.State{Status: uptime.StatusDown}, Skipped: true,
		Result: uptime.Result{Err: "HTTP 403", StatusCode: 403, Blocked: true},
	}))
	state, err := queries.New(pool).GetEnvironmentUptime(ctx, env)
	require.NoError(t, err)
	require.NotNil(t, state.LastError)
	assert.Equal(t, "HTTP 503", *state.LastError, "never \"Down: HTTP 200\"")
	require.NotNil(t, state.LastStatusCode)
	assert.Equal(t, int32(503), *state.LastStatusCode)
}

func TestRecordKeepsAConfirmedOutageThroughRefusals(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	down := uptime.State{Status: uptime.StatusDown, Failures: 3}
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, State: down, Transition: uptime.TransitionDown,
		Result: uptime.Result{Err: "HTTP 503", StatusCode: 503},
	}))
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(time.Minute), State: down, Skipped: true,
		Result: uptime.Result{Err: "HTTP 403", StatusCode: 403, Blocked: true},
	}))
	assert.True(t, hasCheck(t, pool, env, "uptime.down"), "a refusal does not show the shop recovered")
}

func TestRecordFlagsAShopThatKeepsRefusingChecks(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	require.NoError(t, queries.New(pool).SetEnvironmentStatus(ctx, queries.SetEnvironmentStatusParams{Status: "green", ID: env}))

	up := uptime.State{Status: uptime.StatusUp}
	blocked := uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, State: up, Skipped: true,
		Result: uptime.Result{Err: "HTTP 403", StatusCode: 403, Blocked: true},
	}
	for range uptime.BlockedThreshold - 1 {
		require.NoError(t, record(repo, ctx, blocked))
	}
	assert.False(t, hasCheck(t, pool, env, "uptime.blocked"), "a few refused checks are not flagged yet")
	assert.Equal(t, "green", environmentStatus(t, pool, env))

	require.NoError(t, record(repo, ctx, blocked))
	assert.True(t, hasCheck(t, pool, env, "uptime.blocked"))
	assert.Equal(t, "yellow", environmentStatus(t, pool, env))
	assert.Equal(t, "check.uptime.blocked", lastReasonKey(t, pool, env))

	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, State: up, Result: uptime.Result{OK: true, StatusCode: 200},
	}))
	assert.False(t, hasCheck(t, pool, env, "uptime.blocked"), "a check that gets through clears it")
	assert.Equal(t, "green", environmentStatus(t, pool, env))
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

	checks, err := queries.New(pool).GetEnvironmentChecks(ctx, env)
	require.NoError(t, err)
	var found bool
	for _, c := range checks {
		if c.CheckID == "uptime.down" {
			found = true
			assert.Equal(t, "check.uptime.down", *c.MessageKey)
			assert.Equal(t, "Uptime", c.Source)
			assert.JSONEq(t, `{"reason":"timeout"}`, string(c.Params))
		}
	}
	assert.True(t, found)

	// Later checks while down change nothing and record no new status event.
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(5 * time.Minute),
		State: uptime.State{Status: uptime.StatusDown, Failures: 4}, Result: uptime.Result{Err: "timeout"},
	}))
	assert.Len(t, statusEvents(t, pool, env), 1)

	start := now
	result, err := repo.Record(ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(20 * time.Minute), Transition: uptime.TransitionUp,
		State: uptime.State{Status: uptime.StatusUp, Successes: 2}, Result: uptime.Result{OK: true, StatusCode: 200},
	})
	require.NoError(t, err)
	require.Len(t, result.Alerts, 1)
	assert.Equal(t, uptime.AlertRecovered, result.Alerts[0].Kind)
	assert.True(t, result.Alerts[0].StartedAt.Equal(start))
	assert.Equal(t, "yellow", environmentStatus(t, pool, env), "the scrape's finding is back in charge")

	events := statusEvents(t, pool, env)
	require.NotEmpty(t, events)
	latest := events[0]
	for _, e := range events {
		if e.ID > latest.ID {
			latest = e
		}
	}
	assert.Equal(t, "red", latest.OldStatus)
	assert.Equal(t, "yellow", latest.NewStatus)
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

func TestRecordAppliesAnIgnoreSetDuringTheOutage(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	down := uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, Transition: uptime.TransitionDown,
		State: uptime.State{Status: uptime.StatusDown, Failures: 3}, Result: uptime.Result{Err: "timeout"},
	}
	require.NoError(t, record(repo, ctx, down))
	require.Equal(t, "red", environmentStatus(t, pool, env))

	// A member ignores the check; the toggle itself does not recount.
	_, err := pool.Exec(ctx, `UPDATE environment SET ignores = '["uptime.down"]' WHERE id = $1`, env)
	require.NoError(t, err)

	down.Transition = uptime.TransitionNone
	down.CheckedAt = now.Add(5 * time.Minute)
	require.NoError(t, record(repo, ctx, down))
	assert.Equal(t, "green", environmentStatus(t, pool, env))
}

func TestRecordCountsSuppressedAdvisoriesLikeTheScrape(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	// A red advisory the owner suppressed leaves the shop green.
	_, err := pool.Exec(ctx, `INSERT INTO composer_advisory (advisory_id, title, cve) VALUES ('ADV-1', 'T', 'CVE-2026-1')`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO advisory_suppression (organization_id, shop_id, advisory_id, reason)
		SELECT organization_id, shop_id, 'ADV-1', 'patched' FROM environment WHERE id = $1`, env)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO environment_check (environment_id, check_id, level, message, source)
		VALUES ($1, 'security.CVE-2026-1', 'red', 'x', 'Security')`, env)
	require.NoError(t, err)

	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, Transition: uptime.TransitionDown,
		State: uptime.State{Status: uptime.StatusDown, Failures: 3}, Result: uptime.Result{Err: "timeout"},
	}))
	require.Equal(t, "red", environmentStatus(t, pool, env))
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(10 * time.Minute), Transition: uptime.TransitionUp,
		State: uptime.State{Status: uptime.StatusUp, Successes: 2}, Result: uptime.Result{OK: true},
	}))
	assert.Equal(t, "green", environmentStatus(t, pool, env))
}

func TestRecordOwesAlertsUntilMarkedSent(t *testing.T) {
	repo, _, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	down := uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, Transition: uptime.TransitionDown,
		State: uptime.State{Status: uptime.StatusDown, Failures: 3}, Result: uptime.Result{Err: "timeout"},
	}
	res, err := repo.Record(ctx, down)
	require.NoError(t, err)
	require.Len(t, res.Alerts, 1)
	owed := res.Alerts[0]
	assert.Equal(t, uptime.AlertDown, owed.Kind)
	assert.Equal(t, "timeout", owed.Reason)

	// Delivery failed: the next check while down still owes it, and an
	// overlapping check reports the same incident, not a second one.
	down.Transition = uptime.TransitionNone
	down.CheckedAt = now.Add(5 * time.Minute)
	res, err = repo.Record(ctx, down)
	require.NoError(t, err)
	require.Len(t, res.Alerts, 1)
	assert.Equal(t, owed.IncidentID, res.Alerts[0].IncidentID)

	require.NoError(t, repo.MarkAlertSent(ctx, owed))
	down.CheckedAt = now.Add(10 * time.Minute)
	res, err = repo.Record(ctx, down)
	require.NoError(t, err)
	assert.Empty(t, res.Alerts)

	up := uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(20 * time.Minute), Transition: uptime.TransitionUp,
		State: uptime.State{Status: uptime.StatusUp, Successes: 2}, Result: uptime.Result{OK: true},
	}
	res, err = repo.Record(ctx, up)
	require.NoError(t, err)
	require.Len(t, res.Alerts, 1)
	recovered := res.Alerts[0]
	assert.Equal(t, uptime.AlertRecovered, recovered.Kind)
	require.NotNil(t, recovered.ResolvedAt)
	require.NoError(t, repo.MarkAlertSent(ctx, recovered))

	up.Transition = uptime.TransitionNone
	up.CheckedAt = now.Add(25 * time.Minute)
	res, err = repo.Record(ctx, up)
	require.NoError(t, err)
	assert.Empty(t, res.Alerts)
}

func TestRecordStopsOwingOldAlerts(t *testing.T) {
	repo, _, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now, Transition: uptime.TransitionDown,
		State: uptime.State{Status: uptime.StatusDown, Failures: 3}, Result: uptime.Result{Err: "timeout"},
	}))
	require.NoError(t, record(repo, ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(time.Hour), Transition: uptime.TransitionUp,
		State: uptime.State{Status: uptime.StatusUp, Successes: 2}, Result: uptime.Result{OK: true},
	}))
	// Two hours after recovery the "back up" alert is stale.
	res, err := repo.Record(ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now.Add(3 * time.Hour),
		State: uptime.State{Status: uptime.StatusUp, Successes: 5}, Result: uptime.Result{OK: true},
	})
	require.NoError(t, err)
	assert.Empty(t, res.Alerts)
}

func TestRecordDropsStaleAndSupersededAlerts(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	// An incident from before errors were cleaned, resolved, then a new one.
	_, err := pool.Exec(ctx, `INSERT INTO environment_uptime_incident (environment_id, started_at, resolved_at, error)
		VALUES ($1, $2, $3, 'Get "https://e.example/?token=secret": EOF')`, env, now.Add(-30*time.Minute), now.Add(-20*time.Minute))
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO environment_uptime_incident (environment_id, started_at, error)
		VALUES ($1, $2, 'Get "https://e.example/?token=secret": EOF')`, env, now.Add(-10*time.Minute))
	require.NoError(t, err)

	res, err := repo.Record(ctx, uptime.CheckRecord{
		EnvironmentID: env, CheckedAt: now,
		State: uptime.State{Status: uptime.StatusDown, Failures: 5}, Result: uptime.Result{Err: "timeout"},
	})
	require.NoError(t, err)
	require.Len(t, res.Alerts, 1, "the older recovery is superseded by the new incident")
	assert.Equal(t, uptime.AlertDown, res.Alerts[0].Kind)
	assert.Equal(t, uptime.ReasonRequestFailed, res.Alerts[0].Reason)
}

func nextCheck(t *testing.T, q *queries.Queries, environmentID int32) time.Time {
	t.Helper()
	state, err := q.GetEnvironmentUptime(context.Background(), environmentID)
	require.NoError(t, err)
	return state.NextCheckAt.Time
}

func TestClaimDueKeepsSubSecondIntervalsApart(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	require.NoError(t, repo.EnsureMonitors(ctx, now.Add(-time.Hour), 0))
	_, err := repo.ClaimDue(ctx, now, 500*time.Millisecond, 1)
	require.NoError(t, err)
	assert.True(t, nextCheck(t, queries.New(pool), ids[0]).Equal(now.Add(500*time.Millisecond)))
}

func TestRecordMarksWhenHistoryStarts(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	ctx := context.Background()
	env := ids[0]
	q := queries.New(pool)
	require.NoError(t, repo.EnsureMonitors(ctx, now, 0))
	state, err := q.GetEnvironmentUptime(ctx, env)
	require.NoError(t, err)
	assert.False(t, state.HistorySince.Valid, "not before the first rollup")

	for i, skipped := range []bool{true, false} {
		require.NoError(t, record(repo, ctx, uptime.CheckRecord{
			EnvironmentID: env, CheckedAt: now.Add(time.Duration(i) * time.Minute), Skipped: skipped,
			State: uptime.State{Status: uptime.StatusUnknown}, Result: uptime.Result{Err: "timeout"},
		}))
	}
	state, err = q.GetEnvironmentUptime(ctx, env)
	require.NoError(t, err)
	require.True(t, state.HistorySince.Valid)
	assert.True(t, state.HistorySince.Time.Equal(now), "the first check, even a skipped one, and never moved later")
}

// seedLegacyCheck stands in for the old worker, which checked without
// writing history.
func seedLegacyCheck(t *testing.T, pool *pgxpool.Pool, env int32, checkedAt, dueAt time.Time) {
	t.Helper()
	_, err := pool.Exec(context.Background(),
		`UPDATE environment_uptime SET last_checked_at = $2, next_check_at = $3 WHERE environment_id = $1`, env, checkedAt, dueAt)
	require.NoError(t, err)
}

func claimAndRecord(t *testing.T, repo *Repository, env int32, at time.Time, doRecord bool) {
	t.Helper()
	ctx := context.Background()
	mons, err := repo.ClaimDue(ctx, at, 5*time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, mons, 1)
	if doRecord {
		require.NoError(t, record(repo, ctx, uptime.CheckRecord{
			EnvironmentID: env, CheckedAt: at,
			State: uptime.State{Status: uptime.StatusUp}, Result: uptime.Result{StatusCode: 200},
		}))
	}
}

func historySince(t *testing.T, pool *pgxpool.Pool, env int32) time.Time {
	t.Helper()
	state, err := queries.New(pool).GetEnvironmentUptime(context.Background(), env)
	require.NoError(t, err)
	require.True(t, state.HistorySince.Valid)
	return state.HistorySince.Time
}

func TestClaimStartsHistoryAtTheLastCheckWhenTheWorkerWasPaused(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(context.Background(), now, 0))
	friday := now.Add(-72 * time.Hour)
	seedLegacyCheck(t, pool, env, friday, friday.Add(5*time.Minute))

	claimAndRecord(t, repo, env, now, true)
	assert.True(t, historySince(t, pool, env).Equal(friday), "the weekend without checks is not counted as before history")
}

func TestClaimKeepsThePauseWhenTheFirstCheckIsNeverRecorded(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(context.Background(), now, 0))
	friday := now.Add(-72 * time.Hour)
	seedLegacyCheck(t, pool, env, friday, friday.Add(5*time.Minute))

	claimAndRecord(t, repo, env, now, false) // the worker crashed before recording
	claimAndRecord(t, repo, env, now.Add(10*time.Minute), true)
	assert.True(t, historySince(t, pool, env).Equal(friday))
}

func TestRecordStartsHistoryNowWhenTheOldIntervalWasSlow(t *testing.T) {
	repo, pool, ids := setup(t, 1)
	env := ids[0]
	require.NoError(t, repo.EnsureMonitors(context.Background(), now, 0))
	// The old worker ran every hour; this check is on time.
	seedLegacyCheck(t, pool, env, now.Add(-time.Hour), now)

	claimAndRecord(t, repo, env, now, true)
	assert.True(t, historySince(t, pool, env).Equal(now), "an on-time check is not a pause")
}
