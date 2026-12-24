-- +goose Up
-- Everything here lives in the schema "network", next to Mimic's own tables in "public".
-- AI apps that registered themselves to connect through the web (claude.ai, ChatGPT, Gemini).
CREATE TABLE oauth_clients (
  id text PRIMARY KEY,
  provider text NOT NULL CHECK (provider IN ('claude','chatgpt','gemini')),
  redirect_uris text[] NOT NULL,
  auth_method text NOT NULL CHECK (auth_method IN ('none','client_secret_post','client_secret_basic')),
  secret_hash bytea,
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK ((auth_method = 'none') = (secret_hash IS NULL))
);

-- One row is one AI connection: a fixed token (Claude Code) or an authorized web client.
CREATE TABLE mcp_tokens (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL,
  token_hash bytea UNIQUE,
  scope text NOT NULL CHECK (scope IN ('read','read_write')),
  created_by bigint NOT NULL REFERENCES public.users(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz,
  revoked_at timestamptz,
  client_id text REFERENCES oauth_clients(id),
  CHECK ((token_hash IS NULL) <> (client_id IS NULL))
);

CREATE TABLE sites (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX sites_name_idx ON sites(lower(name));

CREATE TABLE devices (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL CHECK (name <> ''),
  vendor text NOT NULL DEFAULT '',
  model text NOT NULL DEFAULT '',
  os_version text NOT NULL DEFAULT '',
  serial text NOT NULL DEFAULT '',
  hostname text NOT NULL DEFAULT '',
  role text NOT NULL DEFAULT 'outro'
    CHECK (role IN ('core','borda','bng','cgnat','acesso','olt','switch','cpe','outro')),
  site_id bigint REFERENCES sites(id) ON DELETE SET NULL,
  -- The Mimic node whose SSH backups feed this device. NULL for devices added by hand.
  node_id bigint UNIQUE REFERENCES public.nodes(id) ON DELETE SET NULL,
  node_name text NOT NULL DEFAULT '',        -- last name seen in Mimic
  node_backup_id bigint NOT NULL DEFAULT 0, -- last row of public.node_backups already imported
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX devices_name_idx ON devices(lower(name));
CREATE INDEX devices_serial_idx ON devices(serial) WHERE serial <> '';
CREATE INDEX devices_hostname_idx ON devices(lower(hostname)) WHERE hostname <> '';

-- A link has no direction: the pair is always stored with device_a_id < device_b_id.
CREATE TABLE links (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  device_a_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  interface_a text NOT NULL DEFAULT '',
  device_b_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  interface_b text NOT NULL DEFAULT '',
  kind text NOT NULL DEFAULT 'outro' CHECK (kind IN ('fibra','radio','cabo','transporte','vpn','outro')),
  role text NOT NULL DEFAULT 'principal' CHECK (role IN ('principal','backup','agregado')),
  capacity_mbps bigint CHECK (capacity_mbps > 0),
  note text NOT NULL DEFAULT '',
  origin text NOT NULL CHECK (origin IN ('usuario','claude_code','deduzida')),
  status text NOT NULL CHECK (status IN ('confirmada','sugerida','rejeitada')),
  reason text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (device_a_id < device_b_id)
);
CREATE UNIQUE INDEX links_pair_idx ON links(device_a_id, device_b_id, interface_a, interface_b);
CREATE INDEX links_b_idx ON links(device_b_id);

CREATE TABLE paths (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL CHECK (name <> ''),
  kind text NOT NULL CHECK (kind IN ('principal','reserva')),
  position int NOT NULL DEFAULT 0,
  note text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX paths_name_idx ON paths(lower(name));

CREATE TABLE path_hops (
  path_id bigint NOT NULL REFERENCES paths(id) ON DELETE CASCADE,
  position int NOT NULL,
  device_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  link_id bigint REFERENCES links(id) ON DELETE SET NULL, -- link used to reach the next hop
  PRIMARY KEY (path_id, position)
);
CREATE INDEX path_hops_device_idx ON path_hops(device_id);

-- device_id is NULL while the user still has to say which device the file belongs to.
CREATE TABLE backups (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  device_id bigint REFERENCES devices(id) ON DELETE CASCADE,
  version int NOT NULL DEFAULT 1,
  filename text NOT NULL,
  vendor text NOT NULL DEFAULT '',
  hostname text NOT NULL DEFAULT '',
  device_candidates jsonb NOT NULL DEFAULT '[]',
  uploaded_by bigint REFERENCES public.users(id), -- NULL when Mimic collected it
  uploaded_at timestamptz NOT NULL DEFAULT now(),
  sha256 bytea NOT NULL,          -- of the clean text without the volatile header
  original_encrypted bytea NOT NULL, -- 12 byte nonce followed by AES-256-GCM ciphertext
  masked_text text NOT NULL,      -- lines joined by \n, no trailing newline
  line_count int NOT NULL,
  masks jsonb NOT NULL DEFAULT '[]',       -- [{line,start,end,type}] positions in masked_text
  suspicions jsonb NOT NULL DEFAULT '[]',  -- [{line,start,end,reason}] positions in masked_text
  mcp_liberado boolean NOT NULL DEFAULT false,
  released_by bigint REFERENCES public.users(id),
  released_at timestamptz,
  -- Fingerprints of dismissed suspicions, never the text.
  dismissed text[] NOT NULL DEFAULT '{}',
  CHECK (NOT mcp_liberado OR device_id IS NOT NULL)
);
CREATE UNIQUE INDEX backups_version_idx ON backups(device_id, version) WHERE device_id IS NOT NULL;
CREATE INDEX backups_pending_idx ON backups(uploaded_at) WHERE NOT mcp_liberado;

-- The literal is a secret: it is stored encrypted, never in clear text or in the audit log.
CREATE TABLE redaction_rules (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name text NOT NULL,
  literal_encrypted bytea,
  key_prefix text NOT NULL DEFAULT '', -- text that comes right before the value, e.g. "auth-token="
  created_by bigint NOT NULL REFERENCES public.users(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  -- Retiring a rule must never reveal a previously hidden secret in history.
  applies_through bigint,
  CHECK (literal_encrypted IS NOT NULL OR key_prefix <> '')
);

CREATE TABLE vendor_approvals (
  vendor text PRIMARY KEY,
  approved_by bigint NOT NULL REFERENCES public.users(id),
  approved_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE reading_queue (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  backup_id bigint NOT NULL UNIQUE REFERENCES backups(id) ON DELETE CASCADE,
  base_backup_id bigint REFERENCES backups(id) ON DELETE SET NULL, -- previous version when only the diff has to be read
  priority int NOT NULL DEFAULT 1000, -- lower comes first
  boosted_at timestamptz,             -- user moved it to the front
  status text NOT NULL DEFAULT 'pendente' CHECK (status IN ('pendente','lendo','lido','parcial')),
  reservation_id uuid,
  reserved_by bigint REFERENCES mcp_tokens(id),
  reserved_until timestamptz,
  delivered int4multirange NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  finished_at timestamptz
);
CREATE UNIQUE INDEX reading_queue_reservation_idx ON reading_queue(reservation_id) WHERE reservation_id IS NOT NULL;
CREATE INDEX reading_queue_order_idx ON reading_queue(boosted_at DESC NULLS LAST, priority, id) WHERE status <> 'lido';

CREATE TABLE inventory_items (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  backup_id bigint NOT NULL REFERENCES backups(id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('interface','ip','vlan','rota','peer_bgp','ospf','servico','firewall','outro')),
  name text NOT NULL,
  attributes jsonb NOT NULL DEFAULT '{}',
  presumed jsonb NOT NULL DEFAULT '{}', -- vendor defaults that are not written in the file
  line_start int NOT NULL CHECK (line_start >= 1),
  line_end int NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (line_end >= line_start),
  UNIQUE (backup_id, kind, name, line_start)
);
CREATE INDEX inventory_attributes_idx ON inventory_items USING gin (attributes jsonb_path_ops);

CREATE TABLE analyses (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  origin text NOT NULL CHECK (origin IN ('mcp','checks')),
  scope text NOT NULL DEFAULT '',
  token_id bigint REFERENCES mcp_tokens(id),
  started_at timestamptz NOT NULL DEFAULT now(),
  finished_at timestamptz,
  summary text NOT NULL DEFAULT '',
  not_verified text NOT NULL DEFAULT ''
);

CREATE TABLE findings (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  fingerprint text NOT NULL UNIQUE,
  check_id text NOT NULL DEFAULT '',
  analysis_id bigint REFERENCES analyses(id) ON DELETE SET NULL,
  title text NOT NULL,
  description text NOT NULL,
  severity text NOT NULL CHECK (severity IN ('critica','alta','media','baixa','info')),
  category text NOT NULL,
  confidence text NOT NULL CHECK (confidence IN ('alta','media','baixa')),
  impact text NOT NULL DEFAULT '',
  fix_commands text NOT NULL DEFAULT '',
  undo_commands text NOT NULL DEFAULT '',
  fix_notes text NOT NULL DEFAULT '',
  access_risk boolean NOT NULL DEFAULT false,
  access_risk_note text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'aberto'
    CHECK (status IN ('aberto','confirmado','falso_positivo','risco_aceito','resolvido')),
  status_reason text NOT NULL DEFAULT '',
  status_by bigint REFERENCES public.users(id),
  status_at timestamptz,
  previous_status text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX findings_list_idx ON findings(status, severity);

CREATE TABLE finding_devices (
  finding_id bigint NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
  device_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  PRIMARY KEY (finding_id, device_id)
);
CREATE INDEX finding_devices_device_idx ON finding_devices(device_id);

CREATE TABLE finding_evidences (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  finding_id bigint NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('config','log')),
  backup_id bigint REFERENCES backups(id) ON DELETE CASCADE,
  line_start int,
  line_end int,
  device_id bigint REFERENCES devices(id) ON DELETE CASCADE,
  log_copy jsonb, -- masked copy of the log records, survives retention
  note text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (kind <> 'config' OR (backup_id IS NOT NULL AND line_start >= 1 AND line_end >= line_start)),
  CHECK (kind <> 'log' OR log_copy IS NOT NULL)
);
CREATE INDEX finding_evidences_finding_idx ON finding_evidences(finding_id);

CREATE TABLE device_addresses (
  address inet PRIMARY KEY,
  device_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX device_addresses_device_idx ON device_addresses(device_id);

CREATE TABLE audit_log (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  at timestamptz NOT NULL DEFAULT now(),
  user_id bigint REFERENCES public.users(id),
  token_id bigint REFERENCES mcp_tokens(id),
  action text NOT NULL,
  target text NOT NULL DEFAULT '',
  detail jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX audit_log_at_idx ON audit_log(at DESC);

CREATE TABLE oauth_codes (
  code_hash bytea PRIMARY KEY,
  client_id text NOT NULL REFERENCES oauth_clients(id) ON DELETE CASCADE,
  user_id bigint NOT NULL REFERENCES public.users(id),
  redirect_uri text NOT NULL,
  challenge text NOT NULL,
  scope text NOT NULL CHECK (scope IN ('read','read_write')),
  name text NOT NULL,
  expires_at timestamptz NOT NULL
);

CREATE TABLE oauth_tokens (
  hash bytea PRIMARY KEY,
  token_id bigint NOT NULL REFERENCES mcp_tokens(id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('access','refresh')),
  expires_at timestamptz NOT NULL,
  rotated_at timestamptz
);
CREATE INDEX ON oauth_tokens (token_id);

-- Device metadata may itself have been inferred from a held file. Expose only
-- the device ID, role and site until the current version is released.
CREATE VIEW mcp_devices AS
SELECT d.id,d.role,s.name AS site,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.name END AS name,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.vendor END AS vendor,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.model END AS model,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.os_version END AS os_version,
 CASE WHEN b.mcp_liberado THEN b.id END AS backup_id,
 CASE WHEN b.mcp_liberado THEN b.version END AS version,
 CASE WHEN b.id IS NULL THEN 'sem_backup'
      WHEN NOT b.mcp_liberado THEN 'aguardando_liberacao'
      WHEN q.status='lendo' AND q.reserved_until<=now()
       THEN CASE WHEN q.delivered='{}' THEN 'pendente' ELSE 'parcial' END
      ELSE coalesce(q.status,'pendente') END AS reading,
 coalesce((SELECT sum(upper(r)-lower(r))*100 FROM unnest(q.delivered) r)
          / nullif(b.line_count,0),0)::int AS coverage
FROM devices d LEFT JOIN sites s ON s.id=d.site_id
LEFT JOIN LATERAL (SELECT id,version,mcp_liberado,line_count FROM backups
 WHERE device_id=d.id ORDER BY version DESC LIMIT 1) b ON true
LEFT JOIN reading_queue q ON q.backup_id=b.id AND b.mcp_liberado;

-- Where the user placed a device on the map. Without a row, the app places it.
CREATE TABLE device_positions (
  device_id bigint PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
  x int NOT NULL CHECK (x BETWEEN -20000 AND 20000),
  y int NOT NULL CHECK (y BETWEEN -20000 AND 20000),
  updated_at timestamptz NOT NULL DEFAULT now()
);


-- Reads an address the AI wrote. Anything else is NULL instead of an error.
-- +goose StatementBegin
CREATE FUNCTION as_inet(value text) RETURNS inet LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE AS $$
BEGIN
  RETURN value::inet;
EXCEPTION WHEN invalid_text_representation THEN
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP SCHEMA network CASCADE;
