-- +goose Up
-- Zabbix servers that Mimic reads. It never writes to them and does not copy their history.
CREATE TABLE zabbix_servers (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL CHECK (name <> ''),
  url text NOT NULL,
  token_encrypted text NOT NULL,
  any_certificate boolean NOT NULL DEFAULT false, -- for a server with a certificate of its own
  version text NOT NULL DEFAULT '',
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX zabbix_servers_name_idx ON zabbix_servers(lower(name));

-- A device is read by SNMP or through a host of Zabbix, never both.
ALTER TABLE device_metrics ALTER COLUMN access_id DROP NOT NULL,
  ADD COLUMN zabbix_id bigint REFERENCES zabbix_servers(id),
  ADD COLUMN zabbix_host text NOT NULL DEFAULT '', -- the number that Zabbix gave to the host
  ADD COLUMN zabbix_name text NOT NULL DEFAULT '',
  ADD CONSTRAINT device_metrics_source CHECK (num_nonnulls(access_id, zabbix_id) = 1 AND (zabbix_id IS NULL) = (zabbix_host = ''));
CREATE INDEX device_metrics_zabbix_idx ON device_metrics(zabbix_id);

-- With an item, the history of the series is in Zabbix. factor brings it to the unit of Mimic.
ALTER TABLE metric_series ADD COLUMN item text NOT NULL DEFAULT '',
  ADD COLUMN item_type smallint NOT NULL DEFAULT 0,
  ADD COLUMN factor double precision NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE metric_series DROP COLUMN factor, DROP COLUMN item_type, DROP COLUMN item;
DELETE FROM device_metrics WHERE zabbix_id IS NOT NULL;
ALTER TABLE device_metrics DROP CONSTRAINT device_metrics_source, DROP COLUMN zabbix_name, DROP COLUMN zabbix_host, DROP COLUMN zabbix_id, ALTER COLUMN access_id SET NOT NULL;
DROP TABLE zabbix_servers;
