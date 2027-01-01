-- Dashboards an organization saved. The built-in one gets a row (is_default)
-- only once its layout was changed. all_shops is explicit, so a dashboard whose
-- last chosen shop was deleted shows nothing instead of everything.
CREATE TABLE dashboard (
  id text PRIMARY KEY,
  organization_id text NOT NULL REFERENCES organization(id) ON DELETE CASCADE,
  name text NOT NULL,
  is_default boolean NOT NULL DEFAULT false,
  all_shops boolean NOT NULL DEFAULT true,
  widgets jsonb NOT NULL,
  created_at timestamp NOT NULL DEFAULT NOW(),
  updated_at timestamp NOT NULL DEFAULT NOW()
);
CREATE INDEX dashboard_organization ON dashboard (organization_id);
CREATE UNIQUE INDEX dashboard_default ON dashboard (organization_id) WHERE is_default;

CREATE TABLE dashboard_shop (
  dashboard_id text NOT NULL REFERENCES dashboard(id) ON DELETE CASCADE,
  shop_id integer NOT NULL REFERENCES shop(id) ON DELETE CASCADE,
  PRIMARY KEY (dashboard_id, shop_id)
);
CREATE INDEX dashboard_shop_shop ON dashboard_shop (shop_id);
