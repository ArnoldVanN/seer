-- Modify "sites" table
ALTER TABLE "sites" ADD COLUMN "top_level_dashboards" boolean NOT NULL DEFAULT false;
