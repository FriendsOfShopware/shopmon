-- Dashboard widgets. All of them look at each shop's default environment only,
-- so a broken staging environment does not turn the dashboard red. The member
-- join scopes every query to an organization the user belongs to. A dashboard_id
-- narrows them to the shops of that saved dashboard.

-- name: ListDashboardAttention :many
-- Open checks grouped across shops, most severe and most common first.
-- Security advisories are left out: they have a list of their own. Overdue
-- tasks and account findings carry per-shop ids, so each kind is one group.
-- The current/recommended values differ per shop and would split a group.
WITH open_check AS (
  SELECT c.environment_id, c.level, c.message, c.message_key,
         (CASE WHEN c.check_id LIKE 'task.%' THEN 'tasks'
               WHEN c.check_id LIKE 'account.%' THEN 'accounts'
               ELSE 'check' END)::text AS kind,
         c.check_id,
         c.params - 'current' - 'recommended' AS params
  FROM shop s
  JOIN member m ON m.organization_id = s.organization_id
  JOIN environment e ON e.id = s.default_environment_id
  JOIN environment_check c ON c.environment_id = e.id
  WHERE m.user_id = sqlc.arg('user_id') AND s.organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('dashboard_id')::text IS NULL OR EXISTS (
    SELECT 1 FROM dashboard d WHERE d.id = sqlc.narg('dashboard_id') AND d.organization_id = s.organization_id
      AND (d.all_shops OR EXISTS (SELECT 1 FROM dashboard_shop ds WHERE ds.dashboard_id = d.id AND ds.shop_id = s.id))))
    AND c.level IN ('red', 'yellow')
    AND c.check_id NOT LIKE 'security.%'
    AND NOT jsonb_exists(e.ignores, c.check_id)
), grouped AS (
  SELECT environment_id, level, message, kind,
         (CASE WHEN kind = 'check' THEN check_id ELSE '' END)::text AS check_id,
         (CASE WHEN kind = 'check' THEN COALESCE(message_key, '') ELSE '' END)::text AS message_key,
         (CASE WHEN kind = 'check' THEN params ELSE '{}'::jsonb END)::jsonb AS params,
         -- Without a key the rendered text is all there is to tell checks apart.
         CASE WHEN kind = 'check' AND message_key IS NULL THEN message END AS plain_message
  FROM open_check
)
SELECT kind, check_id, message_key, params,
       MIN(message)::text AS message,
       BOOL_OR(level = 'red')::bool AS is_red,
       ARRAY_AGG(DISTINCT environment_id ORDER BY environment_id)::int[] AS environment_ids,
       (COUNT(*) OVER ())::int AS total
FROM grouped
GROUP BY kind, check_id, message_key, params, plain_message
ORDER BY is_red DESC, COUNT(DISTINCT environment_id) DESC, kind, check_id, params::text
LIMIT sqlc.arg('max_rows');

-- name: ListDashboardAdvisories :many
-- Open advisories by severity. Reads the check results rather than
-- environment_advisory_match, because only the checks know which advisories
-- the security plugin already mitigates. Suppressions are applied here too, so
-- a new one takes effect before the next scrape.
SELECT (c.params->>'id')::text AS advisory_id,
       COALESCE(a.title, MIN(c.params->>'title'), '')::text AS title,
       a.cve,
       lower(COALESCE(a.severity_override, a.severity, ''))::text AS severity,
       ARRAY_AGG(DISTINCT e.id ORDER BY e.id)::int[] AS environment_ids,
       (COUNT(*) OVER ())::int AS total
FROM shop s
JOIN member m ON m.organization_id = s.organization_id
JOIN environment e ON e.id = s.default_environment_id
JOIN environment_check c ON c.environment_id = e.id
LEFT JOIN composer_advisory a ON a.advisory_id = c.params->>'id'
WHERE m.user_id = sqlc.arg('user_id') AND s.organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('dashboard_id')::text IS NULL OR EXISTS (
    SELECT 1 FROM dashboard d WHERE d.id = sqlc.narg('dashboard_id') AND d.organization_id = s.organization_id
      AND (d.all_shops OR EXISTS (SELECT 1 FROM dashboard_shop ds WHERE ds.dashboard_id = d.id AND ds.shop_id = s.id))))
  AND c.level IN ('red', 'yellow')
  AND c.check_id LIKE 'security.%'
  AND c.params->>'id' <> ''
  AND COALESCE(a.is_visible, true)
  AND NOT jsonb_exists(e.ignores, c.check_id)
  AND NOT EXISTS (
    SELECT 1 FROM advisory_suppression sup
    WHERE sup.shop_id = s.id
      AND sup.advisory_id = a.advisory_id
      AND (sup.environment_id IS NULL OR sup.environment_id = e.id)
      AND sup.revoked_at IS NULL
      AND (sup.expires_at IS NULL OR sup.expires_at > NOW())
  )
GROUP BY c.params->>'id', a.advisory_id
ORDER BY
  CASE lower(COALESCE(a.severity_override, a.severity, ''))
    WHEN 'critical' THEN 5
    WHEN 'high' THEN 4
    WHEN 'medium' THEN 3
    WHEN 'low' THEN 2
    WHEN 'none' THEN 1
    ELSE 0
  END DESC,
  COUNT(DISTINCT e.id) DESC,
  c.params->>'id'
LIMIT sqlc.arg('max_rows');

-- name: ListDashboardEnvironments :many
SELECT e.id, e.status, e.created_at
FROM shop s
JOIN member m ON m.organization_id = s.organization_id
JOIN environment e ON e.id = s.default_environment_id
WHERE m.user_id = sqlc.arg('user_id') AND s.organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('dashboard_id')::text IS NULL OR EXISTS (
    SELECT 1 FROM dashboard d WHERE d.id = sqlc.narg('dashboard_id') AND d.organization_id = s.organization_id
      AND (d.all_shops OR EXISTS (SELECT 1 FROM dashboard_shop ds WHERE ds.dashboard_id = d.id AND ds.shop_id = s.id))));

-- name: ListDashboardStatusEvents :many
SELECT ev.environment_id, ev.old_status, ev.new_status, ev.created_at
FROM shop s
JOIN member m ON m.organization_id = s.organization_id
JOIN environment_status_event ev ON ev.environment_id = s.default_environment_id
WHERE m.user_id = sqlc.arg('user_id') AND s.organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('dashboard_id')::text IS NULL OR EXISTS (
    SELECT 1 FROM dashboard d WHERE d.id = sqlc.narg('dashboard_id') AND d.organization_id = s.organization_id
      AND (d.all_shops OR EXISTS (SELECT 1 FROM dashboard_shop ds WHERE ds.dashboard_id = d.id AND ds.shop_id = s.id))))
  AND ev.created_at >= sqlc.arg('since')
ORDER BY ev.environment_id, ev.created_at, ev.id;

-- name: ListDashboardExtensionVersions :many
-- Version pairs that may be updates; the caller compares them. Covers every
-- environment, like the extension list the count links to.
SELECT ese.extension_name AS name, ese.version, ese.latest_version::text AS latest_version
FROM environment_store_extension ese
JOIN environment e ON e.id = ese.environment_id
JOIN member m ON m.organization_id = e.organization_id
WHERE m.user_id = sqlc.arg('user_id') AND e.organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('dashboard_id')::text IS NULL OR EXISTS (
    SELECT 1 FROM dashboard d WHERE d.id = sqlc.narg('dashboard_id') AND d.organization_id = e.organization_id
      AND (d.all_shops OR EXISTS (SELECT 1 FROM dashboard_shop ds WHERE ds.dashboard_id = d.id AND ds.shop_id = e.shop_id))))
  AND ese.installed AND ese.latest_version <> ese.version
UNION
SELECT ee.name, ee.version, ee.latest_version::text
FROM environment_extension ee
JOIN environment e ON e.id = ee.environment_id
JOIN member m ON m.organization_id = e.organization_id
WHERE m.user_id = sqlc.arg('user_id') AND e.organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('dashboard_id')::text IS NULL OR EXISTS (
    SELECT 1 FROM dashboard d WHERE d.id = sqlc.narg('dashboard_id') AND d.organization_id = e.organization_id
      AND (d.all_shops OR EXISTS (SELECT 1 FROM dashboard_shop ds WHERE ds.dashboard_id = d.id AND ds.shop_id = e.shop_id))))
  AND ee.installed AND ee.latest_version <> ee.version;
