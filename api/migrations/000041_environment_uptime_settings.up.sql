-- Per-environment uptime interval (NULL keeps the worker default) and planned
-- maintenance windows, during which failed checks do not count.
ALTER TABLE "environment_uptime"
  ADD COLUMN "interval_seconds" integer CHECK ("interval_seconds" IN (60, 120, 300, 600));

CREATE TABLE "environment_uptime_maintenance" (
  "id" serial PRIMARY KEY NOT NULL,
  "environment_id" integer NOT NULL REFERENCES "environment"("id") ON DELETE cascade,
  "starts_at" timestamp NOT NULL,
  "ends_at" timestamp NOT NULL,
  "reason" text,
  "created_by" text REFERENCES "user"("id") ON DELETE SET NULL,
  "created_at" timestamp NOT NULL DEFAULT now(),
  CHECK ("ends_at" > "starts_at")
);

CREATE INDEX "idx_environment_uptime_maintenance_env" ON "environment_uptime_maintenance" ("environment_id", "ends_at");
