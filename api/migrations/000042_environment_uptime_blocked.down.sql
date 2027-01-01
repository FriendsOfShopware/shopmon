-- The old worker never removes this check, so it would stay forever.
DELETE FROM "environment_check" WHERE "check_id" = 'uptime.blocked';
ALTER TABLE "environment_uptime" DROP COLUMN IF EXISTS "consecutive_blocked";
