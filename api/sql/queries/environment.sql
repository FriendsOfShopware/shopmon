-- name: ListEnvironmentsByOrganization :many
SELECT e.id, e.name, e.url, e.favicon, e.status, e.shopware_version, e.php_version, e.database_version,
       e.last_scraped_at, e.last_scraped_error, e.created_at, e.shop_id, e.organization_id,
       o.name AS organization_name,
       s.name AS shop_name, s.description AS shop_description
FROM environment e
JOIN organization o ON o.id = e.organization_id
LEFT JOIN shop s ON s.id = e.shop_id
WHERE e.organization_id = $1
ORDER BY e.name;

-- name: GetEnvironmentByID :one
SELECT e.*, o.name AS organization_name, s.name AS shop_name, s.description AS shop_description
FROM environment e
JOIN organization o ON o.id = e.organization_id
LEFT JOIN shop s ON s.id = e.shop_id
WHERE e.id = $1;

-- name: CreateEnvironment :one
INSERT INTO environment (organization_id, shop_id, name, url, client_id, client_secret, shopware_version, environment_token, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
RETURNING id;

-- name: UpdateEnvironment :exec
UPDATE environment SET name = $1, url = $2, client_id = $3, client_secret = $4, ignores = $5, shop_id = $6,
       task_grace_minutes = $7
WHERE id = $8;

-- name: UpdateEnvironmentName :exec
UPDATE environment SET name = $1 WHERE id = $2;

-- name: ReassignShopDefaultEnvironment :exec
-- Before deleting an environment, move any shop that uses it as its default to
-- another environment of the same shop (lowest id), or NULL if none remain. This
-- avoids violating the RESTRICT foreign key shop.default_environment_id -> environment.
UPDATE shop SET default_environment_id = (
    SELECT e.id FROM environment e
    WHERE e.shop_id = shop.id AND e.id != $1
    ORDER BY e.id LIMIT 1
), updated_at = NOW()
WHERE default_environment_id = $1;

-- name: DeleteEnvironment :exec
DELETE FROM environment WHERE id = $1;

-- name: GetEnvironmentExtensions :many
-- Extensions unknown to the Shopware store (everything else lives in the
-- normalized store_extension* tables, linked via environment_store_extension).
SELECT id, environment_id, name, label, active, version, latest_version, installed, installed_at
FROM environment_extension WHERE environment_id = $1 ORDER BY name;

-- name: GetEnvironmentStoreExtensions :many
-- Localized label / short description resolve to the requested language ($2)
-- and fall back to English when that translation is missing.
SELECT ese.id, ese.environment_id, ese.extension_name, ese.label, ese.active, ese.version,
       ese.latest_version, ese.installed, ese.installed_at,
       se.store_link, se.rating_average, se.icon_url,
       COALESCE(t.label, ten.label) AS label_localized,
       COALESCE(t.short_description, ten.short_description) AS short_description
FROM environment_store_extension ese
JOIN store_extension se ON se.name = ese.extension_name
LEFT JOIN store_extension_translation t ON t.extension_name = ese.extension_name AND t.language = $2
LEFT JOIN store_extension_translation ten ON ten.extension_name = ese.extension_name AND ten.language = 'en'
WHERE ese.environment_id = $1
ORDER BY ese.extension_name;

-- name: GetEnvironmentStoreExtensionChangelogs :many
SELECT sev.extension_name, sev.version,
       COALESCE(t.changelog, ten.changelog) AS changelog, sev.released_at
FROM store_extension_version sev
JOIN environment_store_extension ese ON ese.extension_name = sev.extension_name
LEFT JOIN store_extension_version_translation t ON t.extension_version_id = sev.id AND t.language = $2
LEFT JOIN store_extension_version_translation ten ON ten.extension_version_id = sev.id AND ten.language = 'en'
WHERE ese.environment_id = $1
ORDER BY sev.extension_name, sev.version;

-- name: GetEnvironmentScheduledTasks :many
SELECT id, environment_id, task_id, name, status, interval, overdue, last_execution_time, next_execution_time
FROM environment_scheduled_task WHERE environment_id = $1 ORDER BY name;

-- name: GetEnvironmentQueues :many
SELECT id, environment_id, name, size FROM environment_queue WHERE environment_id = $1 ORDER BY name;

-- name: GetEnvironmentCache :one
SELECT id, environment_id, environment, http_cache, cache_adapter FROM environment_cache WHERE environment_id = $1;

-- name: GetEnvironmentChecks :many
SELECT id, environment_id, check_id, level, message, message_key, params, source, link FROM environment_check WHERE environment_id = $1;

-- name: GetEnvironmentSitespeeds :many
SELECT id, environment_id, deployment_id, created_at, ttfb, fully_loaded, largest_contentful_paint, first_contentful_paint, cumulative_layout_shift, transfer_size
FROM environment_sitespeed WHERE environment_id = $1 ORDER BY created_at DESC LIMIT 100;

-- name: GetEnvironmentChangelogs :many
SELECT id, environment_id, extensions, old_shopware_version, new_shopware_version, date
-- id breaks ties on date: inserts use NOW() (the transaction timestamp), so
-- entries written in one transaction share a date and would otherwise order
-- non-deterministically, letting offset pages overlap or skip entries.
FROM environment_changelog WHERE environment_id = $1 ORDER BY date DESC, id DESC LIMIT $2 OFFSET $3;

-- name: CountEnvironmentChangelogs :one
SELECT COUNT(*)::int FROM environment_changelog WHERE environment_id = $1;

-- name: CountEnvironmentDeployments :one
SELECT COUNT(*)::int FROM deployment WHERE environment_id = $1;

-- name: GetEnvironmentLastDeploymentAt :one
SELECT created_at
FROM deployment
WHERE environment_id = $1
ORDER BY created_at DESC
LIMIT 1;

-- name: UpdateEnvironmentSitespeedSettings :exec
UPDATE environment SET sitespeed_enabled = $1, sitespeed_urls = $2 WHERE id = $3;

-- name: GetAllEnvironments :many
SELECT e.id, e.name, e.url, e.client_id, e.client_secret, e.shopware_version, e.php_version, e.database_version,
       e.organization_id, e.ignores, e.last_scraped_at, e.last_scraped_error,
       e.connection_issue_count, e.environment_token, e.sitespeed_enabled, e.sitespeed_urls,
       e.task_grace_minutes, e.account_monitoring_enabled,
       s.name AS shop_name
FROM environment e
LEFT JOIN shop s ON s.id = e.shop_id;

-- name: GetEnvironmentForScrape :one
SELECT e.id, e.name, e.url, e.client_id, e.client_secret, e.shopware_version, e.php_version, e.database_version,
       e.organization_id, e.ignores, e.last_scraped_at, e.last_scraped_error,
       e.connection_issue_count, e.environment_token, e.sitespeed_enabled, e.sitespeed_urls,
       e.task_grace_minutes, e.account_monitoring_enabled,
       s.name AS shop_name
FROM environment e
LEFT JOIN shop s ON s.id = e.shop_id
WHERE e.id = $1;

-- name: UpdateEnvironmentAfterScrape :exec
UPDATE environment SET status = $1, shopware_version = $2, php_version = $3, database_version = $4,
       last_scraped_at = NOW(), last_scraped_error = $5,
       favicon = $6, environment_image = $7, last_changelog = $8, connection_issue_count = 0
WHERE id = $9;

-- name: UpdateEnvironmentImage :exec
UPDATE environment SET environment_image = $1 WHERE id = $2;

-- name: UpdateEnvironmentScrapeError :exec
UPDATE environment SET last_scraped_error = $1, last_scraped_at = NOW(), connection_issue_count = connection_issue_count + 1 WHERE id = $2;

-- The upserts below carry a WHERE ... IS DISTINCT FROM guard on the DO UPDATE:
-- without it Postgres writes a new row version (and WAL) even when every value
-- is unchanged, and the hourly scrape rewrites each row every run.

-- name: UpsertEnvironmentExtension :exec
INSERT INTO environment_extension (environment_id, name, label, active, version, latest_version, installed, installed_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (environment_id, name) DO UPDATE SET label = $3, active = $4, version = $5, latest_version = $6, installed = $7, installed_at = $8
WHERE (environment_extension.label, environment_extension.active, environment_extension.version, environment_extension.latest_version, environment_extension.installed, environment_extension.installed_at)
  IS DISTINCT FROM ($3, $4, $5, $6, $7, $8);

-- name: DeleteEnvironmentExtensionsNotIn :exec
DELETE FROM environment_extension WHERE environment_id = $1 AND name != ALL($2::text[]);

-- name: GetStoreExtensionVersionsByName :many
SELECT id, version, released_at FROM store_extension_version WHERE extension_name = $1;

-- name: UpsertStoreExtension :exec
INSERT INTO store_extension (
  name, store_id, icon_url, producer_name, producer_website, rating_average, store_link,
  release_date, latest_version, last_refreshed_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())
ON CONFLICT (name) DO UPDATE SET
  store_id = $2, icon_url = $3, producer_name = $4, producer_website = $5, rating_average = $6,
  store_link = $7, release_date = $8, latest_version = $9, last_refreshed_at = NOW();

-- name: UpsertStoreExtensionTranslation :exec
-- Localized fields use COALESCE so a failed locale fetch (NULL value) does not
-- erase the previously stored translation for that language.
INSERT INTO store_extension_translation (
  extension_name, language, label, short_description, description, installation_manual
) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (extension_name, language) DO UPDATE SET
  label = COALESCE($3, store_extension_translation.label),
  short_description = COALESCE($4, store_extension_translation.short_description),
  description = COALESCE($5, store_extension_translation.description),
  installation_manual = COALESCE($6, store_extension_translation.installation_manual)
WHERE (store_extension_translation.label, store_extension_translation.short_description, store_extension_translation.description, store_extension_translation.installation_manual)
  IS DISTINCT FROM (COALESCE($3, store_extension_translation.label), COALESCE($4, store_extension_translation.short_description), COALESCE($5, store_extension_translation.description), COALESCE($6, store_extension_translation.installation_manual));

-- name: UpsertStoreExtensionVersion :one
INSERT INTO store_extension_version (extension_name, version, released_at)
VALUES ($1, $2, $3)
ON CONFLICT (extension_name, version) DO UPDATE SET
  released_at = COALESCE($3, store_extension_version.released_at)
RETURNING id;

-- name: UpsertStoreExtensionVersionTranslation :exec
-- COALESCE keeps the existing changelog text when a locale fetch fails (NULL).
INSERT INTO store_extension_version_translation (extension_version_id, language, changelog)
VALUES ($1, $2, $3)
ON CONFLICT (extension_version_id, language) DO UPDATE SET
  changelog = COALESCE($3, store_extension_version_translation.changelog)
WHERE store_extension_version_translation.changelog
  IS DISTINCT FROM COALESCE($3, store_extension_version_translation.changelog);

-- name: UpsertStoreExtensionImage :exec
INSERT INTO store_extension_image (extension_name, url, preview, priority)
VALUES ($1, $2, $3, $4)
ON CONFLICT (extension_name, url) DO UPDATE SET preview = $3, priority = $4
WHERE (store_extension_image.preview, store_extension_image.priority) IS DISTINCT FROM ($3, $4);

-- name: DeleteStoreExtensionImagesNotIn :exec
DELETE FROM store_extension_image WHERE extension_name = $1 AND url != ALL($2::text[]);

-- name: UpsertEnvironmentStoreExtension :exec
INSERT INTO environment_store_extension (environment_id, extension_name, label, version, latest_version, active, installed, installed_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (environment_id, extension_name) DO UPDATE SET
  label = $3, version = $4, latest_version = $5, active = $6, installed = $7, installed_at = $8
WHERE (environment_store_extension.label, environment_store_extension.version, environment_store_extension.latest_version, environment_store_extension.active, environment_store_extension.installed, environment_store_extension.installed_at)
  IS DISTINCT FROM ($3, $4, $5, $6, $7, $8);

-- name: DeleteEnvironmentStoreExtensionsNotIn :exec
DELETE FROM environment_store_extension WHERE environment_id = $1 AND extension_name != ALL($2::text[]);

-- name: GetEnvironmentStoreExtensionImages :many
SELECT sei.extension_name, sei.url, sei.preview, sei.priority
FROM store_extension_image sei
JOIN environment_store_extension ese ON ese.extension_name = sei.extension_name
WHERE ese.environment_id = $1
ORDER BY sei.extension_name, sei.priority DESC;

-- name: UpsertEnvironmentQueue :exec
INSERT INTO environment_queue (environment_id, name, size) VALUES ($1, $2, $3)
ON CONFLICT (environment_id, name) DO UPDATE SET size = $3
WHERE environment_queue.size IS DISTINCT FROM $3;

-- name: DeleteEnvironmentQueuesNotIn :exec
DELETE FROM environment_queue WHERE environment_id = $1 AND name != ALL($2::text[]);

-- name: UpsertEnvironmentScheduledTask :exec
INSERT INTO environment_scheduled_task (environment_id, task_id, name, status, interval, overdue, last_execution_time, next_execution_time)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (environment_id, task_id) DO UPDATE SET name = $3, status = $4, interval = $5, overdue = $6, last_execution_time = $7, next_execution_time = $8
WHERE (environment_scheduled_task.name, environment_scheduled_task.status, environment_scheduled_task.interval, environment_scheduled_task.overdue, environment_scheduled_task.last_execution_time, environment_scheduled_task.next_execution_time)
  IS DISTINCT FROM ($3, $4, $5, $6, $7, $8);

-- name: DeleteEnvironmentScheduledTasksNotIn :exec
DELETE FROM environment_scheduled_task WHERE environment_id = $1 AND task_id != ALL($2::text[]);

-- name: UpsertEnvironmentCache :exec
INSERT INTO environment_cache (environment_id, environment, http_cache, cache_adapter)
VALUES ($1, $2, $3, $4)
ON CONFLICT (environment_id) DO UPDATE SET environment = $2, http_cache = $3, cache_adapter = $4
WHERE (environment_cache.environment, environment_cache.http_cache, environment_cache.cache_adapter) IS DISTINCT FROM ($2, $3, $4);

-- name: DeleteEnvironmentChecksNotIn :exec
-- Uptime checks belong to the uptime loop, so a scrape never removes them.
DELETE FROM environment_check WHERE environment_id = $1 AND check_id != ALL($2::text[])
  AND check_id NOT LIKE 'uptime.%';

-- name: InsertEnvironmentCheck :exec
INSERT INTO environment_check (environment_id, check_id, level, message, message_key, params, source, link)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (environment_id, check_id) DO UPDATE SET level = $3, message = $4, message_key = $5, params = $6, source = $7, link = $8
WHERE (environment_check.level, environment_check.message, environment_check.message_key, environment_check.params, environment_check.source, environment_check.link)
  IS DISTINCT FROM ($3, $4, $5, $6, $7, $8);

-- name: InsertEnvironmentChangelog :exec
INSERT INTO environment_changelog (environment_id, extensions, old_shopware_version, new_shopware_version, date)
VALUES ($1, $2, $3, $4, NOW());

-- name: UpdateEnvironmentActiveDeployment :exec
UPDATE environment SET active_deployment_id = $1 WHERE id = $2;

-- name: GetEnvironmentCredentials :one
SELECT id, url, client_id, client_secret, environment_token FROM environment WHERE id = $1;

-- name: GetEnvironmentsWithSitespeedEnabled :many
SELECT e.id, e.url, e.sitespeed_urls, e.sales_channel_domains, e.active_deployment_id, e.environment_token FROM environment e WHERE e.sitespeed_enabled = true;

-- name: InsertEnvironmentSitespeed :exec
INSERT INTO environment_sitespeed (environment_id, deployment_id, created_at, ttfb, fully_loaded, largest_contentful_paint, first_contentful_paint, cumulative_layout_shift, transfer_size)
VALUES ($1, $2, NOW(), $3, $4, $5, $6, $7, $8);

-- Same insert with an explicit timestamp. Fixtures use it to seed a history that
-- spans days; NOW() would collapse every seeded sample onto the seeding moment.
-- name: InsertEnvironmentSitespeedAt :exec
INSERT INTO environment_sitespeed (environment_id, deployment_id, created_at, ttfb, fully_loaded, largest_contentful_paint, first_contentful_paint, cumulative_layout_shift, transfer_size)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: GetEnvironmentNotificationSubscribers :many
SELECT u.id, u.name, u.email, u.locale
FROM "user" u
JOIN member m ON m.user_id = u.id
JOIN notification_preference np ON np.user_id = u.id
WHERE m.organization_id = @organization_id
  AND np.scope_type = 'environment'
  AND np.scope_id = @environment_id::text
  AND np.channel = ''
  AND np.enabled = true;

-- name: UpdateEnvironmentAccountMonitoring :exec
-- Kept out of UpdateEnvironment: that statement writes the whole row from a
-- generic PATCH, so a caller that omits the flag would silently switch the
-- security feature off.
UPDATE environment SET account_monitoring_enabled = $1 WHERE id = $2;

-- name: GetEnvironmentAccountMonitoring :one
-- Read inside the same transaction as a toggle, so the decision whether this is
-- a real transition cannot be made on a stale value.
SELECT account_monitoring_enabled FROM environment WHERE id = $1 FOR UPDATE;

-- name: UpdateEnvironmentSalesChannelDomains :exec
UPDATE environment SET sales_channel_domains = $2 WHERE id = $1;
