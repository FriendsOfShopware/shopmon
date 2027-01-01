-- Keep one marker per advisory, so the old worker does not send it again.
DELETE FROM "environment_advisory_notified" n
USING "environment_advisory_notified" other
WHERE other."environment_id" = n."environment_id" AND other."advisory_id" = n."advisory_id" AND other."kind" > n."kind";
ALTER TABLE "environment_advisory_notified" DROP CONSTRAINT "environment_advisory_notified_pkey";
ALTER TABLE "environment_advisory_notified" ADD PRIMARY KEY ("environment_id", "advisory_id");
ALTER TABLE "environment_advisory_notified" DROP COLUMN "kind";
