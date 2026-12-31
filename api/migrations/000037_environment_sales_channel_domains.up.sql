-- Storefront domains configured in the shop (Shopware sales channel domains),
-- refreshed by each scrape. Sitespeed URLs may use any of their sites.
ALTER TABLE environment ADD COLUMN IF NOT EXISTS sales_channel_domains jsonb NOT NULL DEFAULT '[]'::jsonb;
