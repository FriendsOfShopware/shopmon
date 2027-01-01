-- Uptime history: check counts and latency per environment and hour, and per
-- day for the 90-day bar. Each check adds to both rows, so any number of
-- worker replicas can write the same hour. Raw check results are not kept.
CREATE TABLE "environment_uptime_hourly" (
  "environment_id" integer NOT NULL REFERENCES "environment"("id") ON DELETE cascade,
  "hour" timestamp NOT NULL,
  -- Checks that answered, failed, and failed while the failure did not count
  -- (Shopmon behind schedule, a deployment settling, canaries unreachable).
  "checks_ok" integer NOT NULL DEFAULT 0,
  "checks_failed" integer NOT NULL DEFAULT 0,
  "checks_skipped" integer NOT NULL DEFAULT 0,
  -- Checks that got an HTTP response, successful or not, and their latency.
  "checks_answered" integer NOT NULL DEFAULT 0,
  "latency_sum_ms" bigint NOT NULL DEFAULT 0,
  "latency_max_ms" integer NOT NULL DEFAULT 0,
  PRIMARY KEY ("environment_id", "hour")
);

CREATE TABLE "environment_uptime_daily" (
  "environment_id" integer NOT NULL REFERENCES "environment"("id") ON DELETE cascade,
  "day" date NOT NULL,
  "checks_ok" integer NOT NULL DEFAULT 0,
  "checks_failed" integer NOT NULL DEFAULT 0,
  "checks_skipped" integer NOT NULL DEFAULT 0,
  "checks_answered" integer NOT NULL DEFAULT 0,
  "latency_sum_ms" bigint NOT NULL DEFAULT 0,
  "latency_max_ms" integer NOT NULL DEFAULT 0,
  -- Bit n is set when hour n (UTC) had a conclusive check: the time that was
  -- actually monitored, so a day that started monitoring at 23:00 is not
  -- counted as 23 hours up.
  "monitored_hours_mask" integer NOT NULL DEFAULT 0,
  PRIMARY KEY ("environment_id", "day")
);

CREATE INDEX "idx_environment_uptime_hourly_hour" ON "environment_uptime_hourly" ("hour");
CREATE INDEX "idx_environment_uptime_daily_day" ON "environment_uptime_daily" ("day");

-- When the worker wrote the environment's first rollup: before it an outage's
-- time counts as observed, after it only hours with a conclusive check do.
-- Set by the first recorded check, not by this migration, because a worker
-- from before it may still be checking.
ALTER TABLE "environment_uptime" ADD COLUMN "history_since" timestamp;
