-- Modify "sites" table
ALTER TABLE "sites" ADD COLUMN "public_only" boolean NOT NULL DEFAULT false;
