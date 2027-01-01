-- What people were told about an advisory: an urgent alert, the optional
-- message about one that is not urgent, or the weekly summary. Kept apart so
-- an advisory that turns urgent after the summary still raises an alert.
-- Everything recorded so far was sent right away and must not be repeated.
ALTER TABLE "environment_advisory_notified" ADD COLUMN "kind" text NOT NULL DEFAULT 'urgent';
ALTER TABLE "environment_advisory_notified" ALTER COLUMN "kind" DROP DEFAULT;
ALTER TABLE "environment_advisory_notified" ADD CONSTRAINT "environment_advisory_notified_kind_check" CHECK ("kind" IN ('urgent', 'routine', 'summary'));
ALTER TABLE "environment_advisory_notified" DROP CONSTRAINT "environment_advisory_notified_pkey";
ALTER TABLE "environment_advisory_notified" ADD PRIMARY KEY ("environment_id", "advisory_id", "kind");
