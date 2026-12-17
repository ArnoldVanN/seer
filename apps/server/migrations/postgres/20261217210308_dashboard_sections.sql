-- Modify "dashboards" table
ALTER TABLE "dashboards" DROP COLUMN "groups", DROP COLUMN "endpoint_keys", ADD COLUMN "sections" jsonb NULL, ADD COLUMN "top_level_endpoints" boolean NOT NULL DEFAULT false;
-- Modify "endpoints" table
ALTER TABLE "endpoints" DROP COLUMN "group_name";
