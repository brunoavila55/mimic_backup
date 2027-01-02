-- +goose Up
-- Mimic pings the address of the node, or this one when it is filled in.
ALTER TABLE devices ADD COLUMN ping boolean NOT NULL DEFAULT false,
  ADD COLUMN ping_address text NOT NULL DEFAULT '';

-- Only the last answer. An old checked_at means that nobody knows how the device is now.
CREATE TABLE device_ping (
  device_id bigint PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
  state text NOT NULL CHECK (state IN ('no_ar','caiu')),
  latency_ms real,
  since timestamptz NOT NULL,
  checked_at timestamptz NOT NULL,
  alerted boolean NOT NULL DEFAULT false -- someone was told about this outage
);

-- Maps drawn by people. Positions are steps of an invisible grid, so everything lines up.
CREATE TABLE drawn_maps (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL CHECK (name <> ''),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX drawn_maps_name_idx ON drawn_maps(lower(name));

CREATE TABLE map_nodes (
  map_id bigint NOT NULL REFERENCES drawn_maps(id) ON DELETE CASCADE,
  device_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  x int NOT NULL CHECK (x BETWEEN 0 AND 400),
  y int NOT NULL CHECK (y BETWEEN 0 AND 400),
  shape text NOT NULL DEFAULT 'retangulo' CHECK (shape IN
    ('retangulo','capsula','hexagono','losango','triangulo','circulo','seta','nuvem','cilindro','escudo')),
  root boolean NOT NULL DEFAULT false, -- the rest of the map is reached through it
  PRIMARY KEY (map_id, device_id)
);
CREATE INDEX map_nodes_device_idx ON map_nodes(device_id);

CREATE TABLE map_lines (
  map_id bigint NOT NULL REFERENCES drawn_maps(id) ON DELETE CASCADE,
  link_id bigint NOT NULL REFERENCES links(id) ON DELETE CASCADE,
  PRIMARY KEY (map_id, link_id)
);
CREATE INDEX map_lines_link_idx ON map_lines(link_id);

-- An address that shows one map without login. Only the hash is kept.
CREATE TABLE tv_links (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  map_id bigint NOT NULL REFERENCES drawn_maps(id) ON DELETE CASCADE,
  name text NOT NULL CHECK (name <> ''),
  token_hash bytea NOT NULL UNIQUE,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz
);
CREATE INDEX tv_links_map_idx ON tv_links(map_id);

-- Which end of a link saw the other one in its list of neighbors, and when.
CREATE TABLE link_sightings (
  link_id bigint NOT NULL REFERENCES links(id) ON DELETE CASCADE,
  device_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  seen_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (link_id, device_id)
);

-- +goose Down
DROP TABLE link_sightings;
DROP TABLE tv_links;
DROP TABLE map_lines;
DROP TABLE map_nodes;
DROP TABLE drawn_maps;
DROP TABLE device_ping;
ALTER TABLE devices DROP COLUMN ping_address, DROP COLUMN ping;
