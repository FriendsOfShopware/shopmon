-- name: EnsureUptimeMonitors :exec
-- Creates the state row for every environment that has none yet. The first
-- check is spread randomly over one interval so a fresh install or a batch of
-- new shops does not get checked in the same second.
INSERT INTO environment_uptime (environment_id, next_check_at)
SELECT e.id, sqlc.arg(now)::timestamp + make_interval(secs => random() * sqlc.arg(spread_seconds)::double precision)
FROM environment e
ON CONFLICT (environment_id) DO NOTHING;

-- name: GetOldestUptimeCheckDue :one
-- The oldest due time; how far it lies in the past is the loop's lag.
SELECT min(next_check_at)::timestamp AS oldest FROM environment_uptime;

-- name: ClaimDueUptimeMonitors :many
-- Claims due monitors and moves their next check one interval ahead in the
-- same statement. SKIP LOCKED lets any number of workers claim side by side
-- without probing the same environment twice. A monitor without history
-- whose check is overdue by more than stale_before (the worker was paused over
-- the upgrade) gets history starting at its last check, so the pause counts as
-- not monitored instead of as time from before history existed. This happens
-- in the claim, so a claimed check that never gets recorded does not hide the
-- pause; a check on time at a slow old interval is not a pause.
WITH due AS (
  SELECT u.environment_id, u.next_check_at AS due_at
  FROM environment_uptime u
  WHERE u.next_check_at <= sqlc.arg(now)::timestamp
  ORDER BY u.next_check_at
  LIMIT sqlc.arg(batch_size)::int
  FOR UPDATE SKIP LOCKED
)
UPDATE environment_uptime u
SET next_check_at = sqlc.arg(now)::timestamp + make_interval(secs => COALESCE(u.interval_seconds::double precision, sqlc.arg(interval_seconds)::double precision)),
    history_since = CASE
      WHEN u.history_since IS NULL AND due.due_at < sqlc.arg(stale_before)::timestamp
        THEN COALESCE(u.last_checked_at, due.due_at)
      ELSE u.history_since
    END
FROM due, environment e
LEFT JOIN deployment d ON d.id = e.active_deployment_id
WHERE u.environment_id = due.environment_id AND e.id = u.environment_id
RETURNING u.environment_id, e.url, u.status, u.consecutive_failures, u.consecutive_successes, d.end_date AS last_deployment_end;

-- name: RecordUptimeCheck :one
-- Stores one check result. next_check_at only moves when a recheck is wanted
-- sooner than the claimed schedule. Returns how many checks in a row were
-- blocked, this one included. Only a response that got through ends the
-- streak; a timeout says nothing about the block, so during a streak it
-- keeps the refusal as the last reason, unless the shop is down: then the
-- real failure is the reason. While down, a refused check keeps
-- the outage's last failure: it is not evidence of the outage. If the last
-- stored check was a success (one of the two needed to recover), the open
-- incident's failure is used instead. The first check also marks when
-- history starts, in the same transaction as its rollup, unless the claim
-- already marked it.
UPDATE environment_uptime
SET status = sqlc.arg(status),
    history_since = COALESCE(history_since, sqlc.arg(checked_at)::timestamp),
    consecutive_blocked = CASE
      WHEN sqlc.arg(blocked)::boolean THEN consecutive_blocked + 1
      WHEN sqlc.arg(answered)::boolean THEN 0
      ELSE consecutive_blocked
    END,
    consecutive_failures = sqlc.arg(consecutive_failures),
    consecutive_successes = sqlc.arg(consecutive_successes),
    last_checked_at = sqlc.arg(checked_at)::timestamp,
    last_status_code = CASE
      WHEN sqlc.arg(blocked)::boolean AND sqlc.arg(status) = 'down' AND last_error IS NOT NULL THEN last_status_code
      WHEN sqlc.arg(blocked)::boolean AND sqlc.arg(status) = 'down' THEN (
        SELECT i.status_code FROM environment_uptime_incident i
        WHERE i.environment_id = sqlc.arg(environment_id) AND i.resolved_at IS NULL)
      WHEN NOT sqlc.arg(answered)::boolean AND consecutive_blocked > 0 AND sqlc.arg(status) <> 'down' THEN last_status_code
      ELSE sqlc.narg(last_status_code)
    END,
    last_latency_ms = sqlc.narg(last_latency_ms),
    last_error = CASE
      WHEN sqlc.arg(blocked)::boolean AND sqlc.arg(status) = 'down' THEN COALESCE(last_error, (
        SELECT i.error FROM environment_uptime_incident i
        WHERE i.environment_id = sqlc.arg(environment_id) AND i.resolved_at IS NULL))
      WHEN NOT sqlc.arg(answered)::boolean AND consecutive_blocked > 0 AND sqlc.arg(status) <> 'down' THEN last_error
      ELSE sqlc.narg(last_error)
    END,
    status_changed_at = CASE WHEN status <> sqlc.arg(status) THEN sqlc.arg(checked_at)::timestamp ELSE status_changed_at END,
    next_check_at = LEAST(next_check_at, COALESCE(sqlc.narg(next_check_at)::timestamp, next_check_at))
WHERE environment_id = sqlc.arg(environment_id)
RETURNING consecutive_blocked;

-- name: OpenUptimeIncident :many
-- Returns the new incident's id (none when one was already open).
INSERT INTO environment_uptime_incident (environment_id, started_at, status_code, error)
VALUES (sqlc.arg(environment_id), sqlc.arg(started_at)::timestamp, sqlc.narg(status_code), sqlc.narg(error))
ON CONFLICT (environment_id) WHERE resolved_at IS NULL DO NOTHING
RETURNING id;

-- name: ResolveUptimeIncident :many
-- Returns the start of the incident it closed (none when nothing was open).
UPDATE environment_uptime_incident
SET resolved_at = sqlc.arg(resolved_at)::timestamp
WHERE environment_id = sqlc.arg(environment_id) AND resolved_at IS NULL
RETURNING started_at;

-- name: CloseRefusalOpenedUptimeIncident :many
-- Closes the open incident when a refusal (401, 403 or 429) opened it, at
-- the given time: the last check before refusals stopped counting. Such an
-- incident never closes on its own any more. Downtime up to that point stays
-- in the history, because some of it may be real. Returns the closed id.
UPDATE environment_uptime_incident
SET resolved_at = GREATEST(started_at, sqlc.arg(resolved_at)::timestamp)
WHERE environment_id = sqlc.arg(environment_id) AND resolved_at IS NULL
  AND status_code IN (401, 403, 429)
RETURNING id;

-- name: ListUptimeIncidentsForAlerts :many
-- Incidents whose alert may still be owed: open ones that started after
-- open_since, and ones resolved after resolved_since.
SELECT id, started_at, resolved_at, status_code, error
FROM environment_uptime_incident
WHERE environment_id = sqlc.arg(environment_id)
  AND ((resolved_at IS NULL AND started_at > sqlc.arg(open_since)::timestamp)
       OR resolved_at > sqlc.arg(resolved_since)::timestamp)
ORDER BY started_at;

-- name: IsUptimeIncidentOpen :one
SELECT EXISTS (SELECT 1 FROM environment_uptime_incident WHERE id = $1 AND resolved_at IS NULL);

-- name: InsertUptimeDownCheck :many
-- Adds the red uptime check while an environment is down. Returns a row only
-- when the check was missing, so the caller knows the status needs a recount.
INSERT INTO environment_check (environment_id, check_id, level, message, message_key, params, source)
VALUES (sqlc.arg(environment_id), 'uptime.down', 'red', 'The shop API health check fails.', 'check.uptime.down', sqlc.arg(params), 'Uptime')
ON CONFLICT (environment_id, check_id) DO NOTHING
RETURNING check_id;

-- name: DeleteUptimeDownCheck :many
-- Removes the red uptime check once an environment is up. Returns a row only
-- when there was one to remove.
DELETE FROM environment_check
WHERE environment_id = $1 AND check_id = 'uptime.down'
RETURNING check_id;

-- name: InsertUptimeBlockedCheck :many
-- Adds the yellow check while a firewall or bot protection refuses the
-- checks. An existing check gets the latest reason and user agent. Returns
-- inserted = true only when the check was missing, so a refreshed message
-- is not a new warning.
INSERT INTO environment_check (environment_id, check_id, level, message, message_key, params, source)
VALUES (sqlc.arg(environment_id), 'uptime.blocked', 'yellow', 'The shop refuses Shopmon''s uptime checks.', 'check.uptime.blocked', sqlc.arg(params), 'Uptime')
ON CONFLICT (environment_id, check_id) DO UPDATE SET params = EXCLUDED.params
WHERE environment_check.params IS DISTINCT FROM EXCLUDED.params
RETURNING check_id, (xmax = 0)::boolean AS inserted;

-- name: DeleteUptimeBlockedCheck :many
DELETE FROM environment_check
WHERE environment_id = $1 AND check_id = 'uptime.blocked'
RETURNING check_id;

-- name: ResetUptimeBlockedStreak :exec
-- Forgets the refusal streak when the blocked check is dropped with the loop
-- off, so a resumed loop does not report blocked without the warning. The
-- scrape holds the environment lock while the uptime writer locks the uptime
-- row first, so a row that is locked is skipped instead of waited on: a
-- worker that still records checks keeps its streak current anyway.
UPDATE environment_uptime u SET consecutive_blocked = 0
FROM (
  SELECT b.environment_id FROM environment_uptime b
  WHERE b.environment_id = sqlc.arg(environment_id) AND b.consecutive_blocked <> 0
  FOR UPDATE SKIP LOCKED
) locked
WHERE u.environment_id = locked.environment_id;

-- name: GetEnvironmentStatusInputs :one
-- What a status recount needs: the current status and the ignored check IDs.
SELECT status, ignores FROM environment WHERE id = $1 FOR UPDATE;

-- name: SetEnvironmentStatus :exec
UPDATE environment SET status = $1 WHERE id = $2;

-- name: GetEnvironmentUptime :one
SELECT * FROM environment_uptime WHERE environment_id = $1;

-- name: AddUptimeHourly :exec
-- Adds one check to its hour. Latency counts for every check that got an
-- HTTP response.
INSERT INTO environment_uptime_hourly (environment_id, hour, checks_ok, checks_failed, checks_skipped, checks_answered, latency_sum_ms, latency_max_ms)
VALUES (sqlc.arg(environment_id), date_trunc('hour', sqlc.arg(checked_at)::timestamp), sqlc.arg(ok), sqlc.arg(failed), sqlc.arg(skipped), sqlc.arg(answered), sqlc.arg(latency_ms)::bigint, sqlc.arg(latency_max_ms))
ON CONFLICT (environment_id, hour) DO UPDATE SET
    checks_ok = environment_uptime_hourly.checks_ok + EXCLUDED.checks_ok,
    checks_failed = environment_uptime_hourly.checks_failed + EXCLUDED.checks_failed,
    checks_skipped = environment_uptime_hourly.checks_skipped + EXCLUDED.checks_skipped,
    checks_answered = environment_uptime_hourly.checks_answered + EXCLUDED.checks_answered,
    latency_sum_ms = environment_uptime_hourly.latency_sum_ms + EXCLUDED.latency_sum_ms,
    latency_max_ms = GREATEST(environment_uptime_hourly.latency_max_ms, EXCLUDED.latency_max_ms);

-- name: AddUptimeDaily :exec
INSERT INTO environment_uptime_daily (environment_id, day, checks_ok, checks_failed, checks_skipped, checks_answered, latency_sum_ms, latency_max_ms, monitored_hours_mask)
VALUES (sqlc.arg(environment_id), (sqlc.arg(checked_at)::timestamp)::date, sqlc.arg(ok), sqlc.arg(failed), sqlc.arg(skipped), sqlc.arg(answered), sqlc.arg(latency_ms)::bigint, sqlc.arg(latency_max_ms), sqlc.arg(hour_mask)::int)
ON CONFLICT (environment_id, day) DO UPDATE SET
    checks_ok = environment_uptime_daily.checks_ok + EXCLUDED.checks_ok,
    checks_failed = environment_uptime_daily.checks_failed + EXCLUDED.checks_failed,
    checks_skipped = environment_uptime_daily.checks_skipped + EXCLUDED.checks_skipped,
    checks_answered = environment_uptime_daily.checks_answered + EXCLUDED.checks_answered,
    latency_sum_ms = environment_uptime_daily.latency_sum_ms + EXCLUDED.latency_sum_ms,
    latency_max_ms = GREATEST(environment_uptime_daily.latency_max_ms, EXCLUDED.latency_max_ms),
    monitored_hours_mask = environment_uptime_daily.monitored_hours_mask | EXCLUDED.monitored_hours_mask;

-- name: ListUptimeHourly :many
SELECT hour, checks_ok, checks_failed, checks_skipped, checks_answered, latency_sum_ms, latency_max_ms
FROM environment_uptime_hourly
WHERE environment_id = sqlc.arg(environment_id) AND hour >= sqlc.arg(since)::timestamp
ORDER BY hour;

-- name: ListUptimeDaily :many
SELECT day, checks_ok, checks_failed, checks_skipped, checks_answered, latency_sum_ms, latency_max_ms, monitored_hours_mask
FROM environment_uptime_daily
WHERE environment_id = sqlc.arg(environment_id) AND day >= sqlc.arg(since)::date
ORDER BY day;

-- name: ListUptimeIncidents :many
-- Every incident that was open at any time since the given moment, newest
-- first. Downtime is computed from all of them; the page lists only some.
SELECT id, started_at, resolved_at, status_code, error
FROM environment_uptime_incident
WHERE environment_id = sqlc.arg(environment_id)
  AND (resolved_at IS NULL OR resolved_at >= sqlc.arg(since)::timestamp)
ORDER BY started_at DESC;

-- name: SetUptimeInterval :execrows
-- A shorter interval takes effect at once instead of after the old one. The
-- state row is created when the loop has not made it yet.
INSERT INTO environment_uptime (environment_id, next_check_at, interval_seconds)
VALUES (sqlc.arg(environment_id), sqlc.arg(now)::timestamp, sqlc.narg(interval_seconds))
ON CONFLICT (environment_id) DO UPDATE
SET interval_seconds = EXCLUDED.interval_seconds,
    next_check_at = LEAST(environment_uptime.next_check_at, sqlc.arg(now)::timestamp + make_interval(secs => COALESCE(EXCLUDED.interval_seconds::double precision, sqlc.arg(default_interval_seconds)::double precision)));

-- name: CreateUptimeMaintenance :one
INSERT INTO environment_uptime_maintenance (environment_id, starts_at, ends_at, reason, created_by)
VALUES (sqlc.arg(environment_id), sqlc.arg(starts_at), sqlc.arg(ends_at), sqlc.narg(reason), sqlc.narg(created_by))
RETURNING id;

-- name: DeleteUptimeMaintenance :execrows
DELETE FROM environment_uptime_maintenance WHERE id = sqlc.arg(id) AND environment_id = sqlc.arg(environment_id);

-- name: LockEnvironmentForUptimeMaintenance :exec
-- Serializes new maintenance windows of one environment, so the limit on
-- upcoming windows holds under parallel requests.
SELECT id FROM environment WHERE id = $1 FOR UPDATE;

-- name: IsUptimeInMaintenance :one
SELECT EXISTS (
  SELECT 1 FROM environment_uptime_maintenance
  WHERE environment_id = sqlc.arg(environment_id)
    AND starts_at <= sqlc.arg(at)::timestamp AND ends_at > sqlc.arg(at)::timestamp
)::boolean;

-- name: CountUpcomingUptimeMaintenance :one
SELECT count(*)::int FROM environment_uptime_maintenance WHERE environment_id = sqlc.arg(environment_id) AND ends_at > sqlc.arg(now)::timestamp;

-- name: ListUptimeMaintenance :many
-- Windows that end after the given moment, soonest first.
SELECT m.id, m.starts_at, m.ends_at, m.reason, m.created_at, u.name AS created_by_name
FROM environment_uptime_maintenance m
LEFT JOIN "user" u ON u.id = m.created_by
WHERE m.environment_id = sqlc.arg(environment_id) AND m.ends_at > sqlc.arg(since)::timestamp
ORDER BY m.starts_at;
