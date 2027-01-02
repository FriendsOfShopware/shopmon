-- What people were told about an advisory: an urgent alert, the optional
-- message about one that is not urgent, or the weekly summary. Kept apart so
-- an advisory that turns urgent after the summary still raises an alert.
-- Everything recorded so far was sent right away and must not be repeated.
ALTER TABLE "environment_advisory_notified" ADD COLUMN "kind" text NOT NULL DEFAULT 'urgent';
ALTER TABLE "environment_advisory_notified" ALTER COLUMN "kind" DROP DEFAULT;
ALTER TABLE "environment_advisory_notified" ADD CONSTRAINT "environment_advisory_notified_kind_check" CHECK ("kind" IN ('urgent', 'routine', 'summary'));
ALTER TABLE "environment_advisory_notified" DROP CONSTRAINT "environment_advisory_notified_pkey";
ALTER TABLE "environment_advisory_notified" ADD PRIMARY KEY ("environment_id", "advisory_id", "kind");

-- Who already got a message that did not reach everybody. Kept until it did, so
-- that the retry leaves them out.
CREATE TABLE "environment_advisory_delivery" (
  "environment_id" integer NOT NULL REFERENCES "environment"("id") ON DELETE cascade,
  "advisory_id" text NOT NULL REFERENCES "composer_advisory"("advisory_id") ON DELETE cascade,
  "kind" text NOT NULL CHECK ("kind" IN ('urgent', 'routine', 'summary')),
  "target" text NOT NULL,
  PRIMARY KEY ("environment_id", "advisory_id", "kind", "target")
);

-- The setting for advisories now only covers urgent ones. Who switched it off
-- must not start getting the weekly summary.
INSERT INTO "notification_preference" ("user_id", "scope_type", "scope_id", "event_type", "channel", "enabled", "config")
SELECT "user_id", "scope_type", "scope_id", 'advisory_summary', "channel", "enabled", "config"
FROM "notification_preference" WHERE "event_type" = 'advisory_detected'
ON CONFLICT DO NOTHING;
INSERT INTO "destination_notification_preference" ("destination_id", "scope_type", "scope_id", "event_type", "channel", "enabled")
SELECT "destination_id", "scope_type", "scope_id", 'advisory_summary', "channel", "enabled"
FROM "destination_notification_preference" WHERE "event_type" = 'advisory_detected'
ON CONFLICT DO NOTHING;
