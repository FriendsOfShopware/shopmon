-- name: ListDashboards :many
SELECT d.id, d.name, d.is_default, d.all_shops, d.widgets,
       COALESCE(ARRAY_AGG(ds.shop_id ORDER BY ds.shop_id) FILTER (WHERE ds.shop_id IS NOT NULL), '{}')::int[] AS shop_ids
FROM dashboard d
LEFT JOIN dashboard_shop ds ON ds.dashboard_id = d.id
WHERE d.organization_id = $1
GROUP BY d.id
ORDER BY d.is_default DESC, d.created_at, d.id;

-- name: InsertDashboard :exec
INSERT INTO dashboard (id, organization_id, name, all_shops, widgets)
VALUES ($1, $2, $3, $4, $5);

-- name: UpsertDefaultDashboard :exec
INSERT INTO dashboard (id, organization_id, name, is_default, all_shops, widgets)
VALUES ($1, $2, '', true, true, $3)
ON CONFLICT (organization_id) WHERE is_default
DO UPDATE SET widgets = EXCLUDED.widgets, updated_at = NOW();

-- name: UpdateDashboard :execrows
UPDATE dashboard SET name = $3, all_shops = $4, widgets = $5, updated_at = NOW()
WHERE id = $1 AND organization_id = $2 AND NOT is_default;

-- name: DeleteDashboard :execrows
DELETE FROM dashboard WHERE id = $1 AND organization_id = $2 AND NOT is_default;

-- name: DeleteDefaultDashboard :exec
DELETE FROM dashboard WHERE organization_id = $1 AND is_default;

-- name: ClearDashboardShops :exec
DELETE FROM dashboard_shop WHERE dashboard_id = $1;

-- name: AddDashboardShops :execrows
-- Shops of another organization are left out; the caller compares the count.
INSERT INTO dashboard_shop (dashboard_id, shop_id)
SELECT sqlc.arg(dashboard_id)::text, s.id FROM shop s
WHERE s.organization_id = sqlc.arg(organization_id) AND s.id = ANY(sqlc.arg(shop_ids)::int[]);
