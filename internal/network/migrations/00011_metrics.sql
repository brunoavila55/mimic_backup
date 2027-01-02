-- +goose Up
-- How to read devices by SNMP. Several devices share one access. The secrets are encrypted together.
CREATE TABLE snmp_accesses (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL CHECK (name <> ''),
  v3 boolean NOT NULL DEFAULT false, -- otherwise a community, for SNMP 1 and 2c
  username text NOT NULL DEFAULT '',
  auth text NOT NULL DEFAULT '' CHECK (auth IN ('','md5','sha','sha256','sha512')),
  privacy text NOT NULL DEFAULT '' CHECK (privacy IN ('','des','aes','aes256')),
  secrets_encrypted text NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX snmp_accesses_name_idx ON snmp_accesses(lower(name));

-- A row here means that Mimic reads the device every minute.
CREATE TABLE device_metrics (
  device_id bigint PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
  access_id bigint NOT NULL REFERENCES snmp_accesses(id),
  address text NOT NULL DEFAULT '', -- empty uses the address of the node
  port int NOT NULL DEFAULT 161 CHECK (port BETWEEN 1 AND 65535),
  only_v1 boolean NOT NULL DEFAULT false, -- it did not answer to 2c
  brand text NOT NULL DEFAULT '',
  about text NOT NULL DEFAULT '', -- what the device says about itself
  uptime_s bigint,
  problem text NOT NULL DEFAULT '', -- of the last reading, for people
  read_at timestamptz,
  updated_at timestamptz NOT NULL DEFAULT now() -- by a person
);
CREATE INDEX device_metrics_access_idx ON device_metrics(access_id);

-- Ports are known by name: the number changes when the device restarts.
CREATE TABLE device_ports (
  device_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  name text NOT NULL,
  position int NOT NULL,
  alias text NOT NULL DEFAULT '',
  speed_mbps bigint NOT NULL DEFAULT 0,
  up boolean NOT NULL,
  in_bps real,
  out_bps real,
  read_at timestamptz NOT NULL,
  PRIMARY KEY (device_id, name)
);

-- One line of a chart. instance is the port, the board or the sensor.
CREATE TABLE metric_series (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  device_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind text NOT NULL,
  instance text NOT NULL DEFAULT '',
  value real NOT NULL,
  read_at timestamptz NOT NULL,
  UNIQUE (device_id, kind, instance)
);

-- Each table is split by time, so old data leaves at once, without a slow DELETE.
CREATE TABLE samples_minute (series_id bigint NOT NULL, at timestamptz NOT NULL, value real NOT NULL, PRIMARY KEY (series_id, at)) PARTITION BY RANGE (at);
CREATE TABLE samples_5min (series_id bigint NOT NULL, at timestamptz NOT NULL, low real NOT NULL, mean real NOT NULL, high real NOT NULL, PRIMARY KEY (series_id, at)) PARTITION BY RANGE (at);
CREATE TABLE samples_hour (series_id bigint NOT NULL, at timestamptz NOT NULL, low real NOT NULL, mean real NOT NULL, high real NOT NULL, PRIMARY KEY (series_id, at)) PARTITION BY RANGE (at);

-- Until when the tables above are already summed up.
CREATE TABLE samples_progress (
  only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
  five_minutes timestamptz NOT NULL,
  hour timestamptz NOT NULL
);

-- Creates the parts for now and next, and drops the ones past the time that Mimic keeps:
-- 7 days by minute, 90 days by 5 minutes and 2 years by hour.
-- +goose StatementBegin
CREATE FUNCTION prepare_samples(moment timestamptz) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  rule record;
  part record;
  first_day timestamp;
BEGIN
  FOR rule IN SELECT * FROM (VALUES
    ('samples_minute', 'day', interval '1 day', interval '7 days'),
    ('samples_5min', 'month', interval '1 month', interval '90 days'),
    ('samples_hour', 'year', interval '1 year', interval '2 years')) AS r(parent, unit, step, keep)
  LOOP
    FOR i IN 0..1 LOOP
      first_day := date_trunc(rule.unit, moment AT TIME ZONE 'UTC') + i * rule.step;
      EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF %I FOR VALUES FROM (%L) TO (%L)',
        rule.parent || '_' || to_char(first_day, 'YYYYMMDD'), rule.parent,
        first_day AT TIME ZONE 'UTC', (first_day + rule.step) AT TIME ZONE 'UTC');
    END LOOP;
    FOR part IN SELECT c.relname FROM pg_inherits h JOIN pg_class c ON c.oid = h.inhrelid
      WHERE h.inhparent = rule.parent::regclass
      AND to_date(right(c.relname, 8), 'YYYYMMDD') + rule.step < (moment - rule.keep) AT TIME ZONE 'UTC'
    LOOP
      EXECUTE format('DROP TABLE %I', part.relname);
    END LOOP;
  END LOOP;
END $$;
-- +goose StatementEnd

ALTER TABLE map_lines ADD COLUMN traffic boolean NOT NULL DEFAULT true,
  ADD COLUMN numbers boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE map_lines DROP COLUMN numbers, DROP COLUMN traffic;
DROP FUNCTION prepare_samples(timestamptz);
DROP TABLE samples_progress;
DROP TABLE samples_hour;
DROP TABLE samples_5min;
DROP TABLE samples_minute;
DROP TABLE metric_series;
DROP TABLE device_ports;
DROP TABLE device_metrics;
DROP TABLE snmp_accesses;
