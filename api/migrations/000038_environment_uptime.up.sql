-- Uptime checks: one state row per environment and one row per downtime
-- incident. Checks run in a loop inside the worker, not through the job queue;
-- next_check_at is the only coordination point between worker replicas.
CREATE TABLE "environment_uptime" (
  "environment_id" integer PRIMARY KEY REFERENCES "environment"("id") ON DELETE cascade,
  -- unknown | up | down
  "status" text NOT NULL DEFAULT 'unknown',
  "consecutive_failures" integer NOT NULL DEFAULT 0,
  "consecutive_successes" integer NOT NULL DEFAULT 0,
  "next_check_at" timestamp NOT NULL,
  "last_checked_at" timestamp,
  "last_status_code" integer,
  "last_latency_ms" integer,
  "last_error" text,
  "status_changed_at" timestamp
);

CREATE INDEX "idx_environment_uptime_next_check" ON "environment_uptime" ("next_check_at");

CREATE TABLE "environment_uptime_incident" (
  "id" serial PRIMARY KEY NOT NULL,
  "environment_id" integer NOT NULL REFERENCES "environment"("id") ON DELETE cascade,
  "started_at" timestamp NOT NULL,
  "resolved_at" timestamp,
  "status_code" integer,
  "error" text
);

CREATE INDEX "idx_environment_uptime_incident_env" ON "environment_uptime_incident" ("environment_id", "started_at" DESC);

-- At most one open incident per environment, so two workers that both see the
-- third failure cannot open two incidents.
CREATE UNIQUE INDEX "idx_environment_uptime_incident_open" ON "environment_uptime_incident" ("environment_id")
  WHERE "resolved_at" IS NULL;
