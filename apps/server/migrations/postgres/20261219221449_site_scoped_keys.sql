-- Drop index "alert_targets_key_key" from table: "alert_targets"
DROP INDEX "alert_targets_key_key";
-- Create index "alerttarget_site_key" to table: "alert_targets"
CREATE UNIQUE INDEX "alerttarget_site_key" ON "alert_targets" ("site", "key");
-- Drop index "dashboards_key_key" from table: "dashboards"
DROP INDEX "dashboards_key_key";
-- Create index "dashboard_site_key" to table: "dashboards"
CREATE UNIQUE INDEX "dashboard_site_key" ON "dashboards" ("site", "key");
-- Drop index "endpoints_key_key" from table: "endpoints"
DROP INDEX "endpoints_key_key";
-- Create index "endpoint_site_key" to table: "endpoints"
CREATE UNIQUE INDEX "endpoint_site_key" ON "endpoints" ("site", "key");
-- Drop index "maintenance_windows_key_key" from table: "maintenance_windows"
DROP INDEX "maintenance_windows_key_key";
-- Create index "maintenancewindow_site_key" to table: "maintenance_windows"
CREATE UNIQUE INDEX "maintenancewindow_site_key" ON "maintenance_windows" ("site", "key");
-- References were global keys. Rewrite them to refs, site/key for a site's
-- item, so they keep naming the same rows. Config sync rewrites the config's
-- rows again on its next run.
CREATE FUNCTION pg_temp.endpoint_ref(k text) RETURNS text LANGUAGE sql AS $$
  SELECT coalesce((SELECT CASE WHEN site = '' THEN key ELSE site || '/' || key END FROM endpoints WHERE key = k), k)
$$;
CREATE FUNCTION pg_temp.dashboard_ref(k text) RETURNS text LANGUAGE sql AS $$
  SELECT coalesce((SELECT CASE WHEN site = '' THEN key ELSE site || '/' || key END FROM dashboards WHERE key = k), k)
$$;
CREATE FUNCTION pg_temp.target_ref(k text) RETURNS text LANGUAGE sql AS $$
  SELECT coalesce((SELECT CASE WHEN site = '' THEN key ELSE site || '/' || key END FROM alert_targets WHERE key = k), k)
$$;
CREATE FUNCTION pg_temp.endpoint_refs(a jsonb) RETURNS jsonb LANGUAGE sql AS $$
  SELECT coalesce(jsonb_agg(to_jsonb(pg_temp.endpoint_ref(k)) ORDER BY i), '[]'::jsonb)
  FROM jsonb_array_elements_text(a) WITH ORDINALITY AS r(k, i)
$$;
-- The length checks are in CASE because Postgres may evaluate either side of
-- an AND first, and jsonb_array_length fails on a JSON null.
UPDATE "dashboards" SET "sections" = (
  SELECT jsonb_agg(jsonb_set(s, '{endpoints}', pg_temp.endpoint_refs(coalesce(s -> 'endpoints', '[]'::jsonb))) ORDER BY i)
  FROM jsonb_array_elements("sections") WITH ORDINALITY AS r(s, i)
) WHERE CASE WHEN jsonb_typeof("sections") = 'array' THEN jsonb_array_length("sections") > 0 END;
UPDATE "sites" SET "dashboards" = (
  SELECT jsonb_agg(to_jsonb(pg_temp.dashboard_ref(k)) ORDER BY i)
  FROM jsonb_array_elements_text("dashboards") WITH ORDINALITY AS r(k, i)
) WHERE CASE WHEN jsonb_typeof("dashboards") = 'array' THEN jsonb_array_length("dashboards") > 0 END;
UPDATE "maintenance_windows" SET "spec" = convert_to(jsonb_set(
  convert_from("spec", 'UTF8')::jsonb, '{endpoints}', pg_temp.endpoint_refs(convert_from("spec", 'UTF8')::jsonb -> 'endpoints')
)::text, 'UTF8') WHERE jsonb_typeof(convert_from("spec", 'UTF8')::jsonb -> 'endpoints') = 'array';
UPDATE "endpoints" SET "spec" = convert_to(jsonb_set(
  convert_from("spec", 'UTF8')::jsonb, '{alerts}', (
    SELECT jsonb_agg(CASE WHEN a ? 'target' THEN jsonb_set(a, '{target}', to_jsonb(pg_temp.target_ref(a ->> 'target'))) ELSE a END ORDER BY i)
    FROM jsonb_array_elements(convert_from("spec", 'UTF8')::jsonb -> 'alerts') WITH ORDINALITY AS r(a, i)
  )
)::text, 'UTF8') WHERE CASE WHEN jsonb_typeof(convert_from("spec", 'UTF8')::jsonb -> 'alerts') = 'array' THEN jsonb_array_length(convert_from("spec", 'UTF8')::jsonb -> 'alerts') > 0 END;
UPDATE "notifications" SET "target" = pg_temp.target_ref("target"),
  "event" = jsonb_set("event", '{target}', to_jsonb(pg_temp.target_ref("target")));
