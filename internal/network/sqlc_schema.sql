-- Only for sqlc: the parts of Mimic's tables that the queries use.
CREATE TABLE users (id bigint PRIMARY KEY, username text NOT NULL, name text NOT NULL, role text NOT NULL, disabled_at timestamptz);
CREATE TABLE nodes (id bigint PRIMARY KEY, name text NOT NULL, vendor text NOT NULL, "group" text NOT NULL, device_model text NOT NULL, os_version text NOT NULL, serial text NOT NULL, deleted_at timestamptz);
CREATE TABLE node_backups (id bigint PRIMARY KEY, node_id bigint NOT NULL, config text NOT NULL, status text NOT NULL, created_at timestamptz NOT NULL, deleted_at timestamptz);
