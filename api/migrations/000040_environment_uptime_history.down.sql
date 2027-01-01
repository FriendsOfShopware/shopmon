ALTER TABLE "environment_uptime" DROP COLUMN IF EXISTS "history_since";
DROP TABLE IF EXISTS "environment_uptime_daily";
DROP TABLE IF EXISTS "environment_uptime_hourly";
