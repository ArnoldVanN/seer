-- Create "replicas" table
CREATE TABLE "replicas" ("id" character varying NOT NULL, "hostname" character varying NOT NULL, "key_id" character varying NOT NULL DEFAULT '', "last_heartbeat" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "replica_last_heartbeat" to table: "replicas"
CREATE INDEX "replica_last_heartbeat" ON "replicas" ("last_heartbeat");
