-- Dashboard widgets. All of them look at each shop's default environment only,
-- so a broken staging environment does not turn the dashboard red. The member
-- join scopes every query to an organization the user belongs to. A dashboard_id
-- narrows them to the shops of that saved dashboard.

-- name: ListDashboardChecks :many
-- Open checks grouped across shops, most severe and most common first.
-- Security advisories are left out: ListDashboardAdvisories turns them into updates, and
-- ListDashboardOutages covers downtime. Overdue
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
    AND c.check_id <> 'uptime.down'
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
       ARRAY_AGG(DISTINCT environment_id ORDER BY environment_id)::int[] AS environment_ids
FROM grouped
GROUP BY kind, check_id, message_key, params, plain_message
ORDER BY is_red DESC, COUNT(DISTINCT environment_id) DESC, kind, check_id, params::text;

-- name: ListDashboardAdvisories :many
-- Open advisories per shop with what resolves them. Reads the check results
-- rather than environment_advisory_match, because only the checks know what the
-- security plugin mitigates or could fix. Suppressions are applied here too, so
-- a new one takes effect before the next scrape.
SELECT e.id AS environment_id,
       (c.params->>'id')::text AS advisory_id,
       COALESCE(a.title, c.params->>'title', '')::text AS title,
       lower(COALESCE(a.severity_override, a.severity, ''))::text AS severity,
       COALESCE(c.message_key, '')::text AS message_key,
       COALESCE(c.params->>'package', '')::text AS package_name,
       COALESCE(c.params->>'securityPluginFixVersion', '')::text AS plugin_fix_version,
       e.shopware_version,
       COALESCE(a.first_patched_versions, '{}')::jsonb AS first_patched_versions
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
ORDER BY e.id, c.check_id;

-- name: ListDashboardOutages :many
-- Shops that are down, and shops Shopmon repeatedly failed to read. The rest of
-- the dashboard shows outdated data for the latter. Down follows the uptime
-- check, which also turns the shop red, so both agree and ignoring it works.
SELECT e.id AS environment_id, (c.id IS NOT NULL)::bool AS is_down, i.started_at
FROM shop s
JOIN member m ON m.organization_id = s.organization_id
JOIN environment e ON e.id = s.default_environment_id
LEFT JOIN environment_check c ON c.environment_id = e.id AND c.check_id = 'uptime.down' AND NOT jsonb_exists(e.ignores, c.check_id)
LEFT JOIN environment_uptime_incident i ON i.environment_id = e.id AND i.resolved_at IS NULL
WHERE m.user_id = sqlc.arg('user_id') AND s.organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('dashboard_id')::text IS NULL OR EXISTS (
    SELECT 1 FROM dashboard d WHERE d.id = sqlc.narg('dashboard_id') AND d.organization_id = s.organization_id
      AND (d.all_shops OR EXISTS (SELECT 1 FROM dashboard_shop ds WHERE ds.dashboard_id = d.id AND ds.shop_id = s.id))))
  AND (c.id IS NOT NULL OR e.connection_issue_count >= 3)
ORDER BY e.id;

-- name: ListDashboardExtensionVersions :many
-- Version pairs that may be updates; the caller compares them.
SELECT e.id AS environment_id, x.extension_name AS name, x.version, x.latest_version::text AS latest_version
FROM shop s
JOIN member m ON m.organization_id = s.organization_id
JOIN environment e ON e.id = s.default_environment_id
JOIN environment_store_extension x ON x.environment_id = e.id
WHERE m.user_id = sqlc.arg('user_id') AND s.organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('dashboard_id')::text IS NULL OR EXISTS (
    SELECT 1 FROM dashboard d WHERE d.id = sqlc.narg('dashboard_id') AND d.organization_id = s.organization_id
      AND (d.all_shops OR EXISTS (SELECT 1 FROM dashboard_shop ds WHERE ds.dashboard_id = d.id AND ds.shop_id = s.id))))
  AND x.installed AND x.latest_version <> x.version
UNION
SELECT e.id AS environment_id, x.name AS name, x.version, x.latest_version::text AS latest_version
FROM shop s
JOIN member m ON m.organization_id = s.organization_id
JOIN environment e ON e.id = s.default_environment_id
JOIN environment_extension x ON x.environment_id = e.id
WHERE m.user_id = sqlc.arg('user_id') AND s.organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('dashboard_id')::text IS NULL OR EXISTS (
    SELECT 1 FROM dashboard d WHERE d.id = sqlc.narg('dashboard_id') AND d.organization_id = s.organization_id
      AND (d.all_shops OR EXISTS (SELECT 1 FROM dashboard_shop ds WHERE ds.dashboard_id = d.id AND ds.shop_id = s.id))))
  AND x.installed AND x.latest_version <> x.version
ORDER BY environment_id, name;
