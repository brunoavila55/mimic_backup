-- +goose Up
-- The networks of the company, typed by a person. What is in use comes from the backups.
CREATE TABLE ipam_networks (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  prefix cidr NOT NULL UNIQUE,
  name text NOT NULL,
  created_by bigint NOT NULL REFERENCES public.users(id),
  created_at timestamptz NOT NULL DEFAULT now()
);

-- Blocks set apart for a configuration that is not in any backup yet.
CREATE TABLE ipam_reservations (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  prefix cidr NOT NULL,
  name text NOT NULL CHECK (name <> ''),
  created_by bigint NOT NULL REFERENCES public.users(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  EXCLUDE USING gist (prefix inet_ops WITH &&)
);

-- What each subnet is for. A name typed by a person is never replaced by the LLM.
CREATE TABLE ipam_labels (
  prefix cidr PRIMARY KEY,
  name text NOT NULL CHECK (name <> ''),
  origin text NOT NULL CHECK (origin IN ('usuario','llm')),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- At most one row. The key is encrypted and never leaves the server.
CREATE TABLE llm_settings (
  only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
  provider text NOT NULL CHECK (provider IN ('selfhost','cloudflare')),
  base_url text NOT NULL DEFAULT '',
  account_id text NOT NULL DEFAULT '',
  model text NOT NULL CHECK (model <> ''),
  key_encrypted text NOT NULL DEFAULT '',
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE ipam_networks, ipam_reservations, ipam_labels, llm_settings;
