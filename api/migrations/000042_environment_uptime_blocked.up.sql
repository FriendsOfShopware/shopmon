-- Checks in a row that a firewall, bot protection or password refused. After
-- a few of them the uptime loop adds a yellow "blocked" check instead of
-- counting downtime it cannot see.
ALTER TABLE "environment_uptime" ADD COLUMN "consecutive_blocked" integer NOT NULL DEFAULT 0;
