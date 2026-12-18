-- Modify "alert_targets" table. Rows so far were all created through the API.
ALTER TABLE "alert_targets" ADD COLUMN "site" character varying NOT NULL DEFAULT '', ADD COLUMN "source" character varying NOT NULL DEFAULT 'config';
UPDATE "alert_targets" SET "source" = 'api';
-- Modify "notifications" table. Events queued for a provider from the removed alerting section can't be sent anymore.
DELETE FROM "notifications" WHERE "alert_type" NOT LIKE 'target:%';
UPDATE "notifications" SET "alert_type" = substr("alert_type", 8);
ALTER TABLE "notifications" RENAME COLUMN "alert_type" TO "target";
-- Rename index "notification_endpoint_id_alert_type_id" to "notification_endpoint_id_target_id"
ALTER INDEX "notification_endpoint_id_alert_type_id" RENAME TO "notification_endpoint_id_target_id";
-- Alerts created through the API name a provider in "type". Each becomes the target of the same key, such as one named discord.
CREATE FUNCTION pg_temp.alerts_to_targets(spec bytea) RETURNS bytea LANGUAGE sql AS $$
  SELECT CASE WHEN jsonb_typeof(s->'alerts') = 'array' THEN convert_to(jsonb_set(s, '{alerts}', (
    SELECT coalesce(jsonb_agg((a - 'type') || jsonb_build_object('target', coalesce(nullif(a->>'target', ''), a->>'type', '')) ORDER BY i), '[]'::jsonb)
    FROM jsonb_array_elements(s->'alerts') WITH ORDINALITY AS x(a, i)))::text, 'UTF8') ELSE spec END
  FROM (SELECT convert_from(spec, 'UTF8')::jsonb AS s) j
$$;
UPDATE "endpoints" SET "spec" = pg_temp.alerts_to_targets("spec");
UPDATE "check_templates" SET "spec" = pg_temp.alerts_to_targets("spec");
