-- +goose Up
-- The FTP server that receives the backups of UNM2000. It starts off.
CREATE TABLE unm_settings (
  id boolean PRIMARY KEY DEFAULT true CHECK (id),
  enabled boolean NOT NULL DEFAULT false,
  allowed text[] NOT NULL DEFAULT '{}', -- the only addresses that may connect
  public_ip text NOT NULL DEFAULT '',   -- where the sender finds Mimic, told in passive mode
  password_hash text NOT NULL DEFAULT '',
  keep_days integer NOT NULL DEFAULT 90 CHECK (keep_days BETWEEN 1 AND 3650),
  max_gb integer NOT NULL DEFAULT 20 CHECK (max_gb BETWEEN 1 AND 10000),
  CHECK (NOT enabled OR (cardinality(allowed) > 0 AND public_ip <> '' AND password_hash <> ''))
);
INSERT INTO unm_settings DEFAULT VALUES;

-- The content is on the disk, encrypted. Equal files share the same one.
CREATE TABLE unm_files (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  path text NOT NULL CHECK (path <> ''), -- folder and name that the sender gave
  size bigint NOT NULL CHECK (size >= 0),
  sha256 bytea NOT NULL,
  blob text NOT NULL,
  kind text NOT NULL,
  from_ip text NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX unm_files_sha256_idx ON unm_files(sha256, id);
CREATE INDEX unm_files_blob_idx ON unm_files(blob);
CREATE INDEX unm_files_received_idx ON unm_files(received_at);

-- +goose Down
DROP TABLE unm_files;
DROP TABLE unm_settings;
