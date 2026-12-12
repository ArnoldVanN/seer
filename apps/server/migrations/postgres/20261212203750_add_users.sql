-- Create "users" table
CREATE TABLE "users" ("id" character varying NOT NULL, "name" character varying NOT NULL, "email" character varying NOT NULL DEFAULT '', "username" character varying NOT NULL DEFAULT '', "role" character varying NOT NULL DEFAULT 'none', "blocked" boolean NOT NULL DEFAULT false, "created_at" timestamptz NOT NULL, "last_sign_in_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
