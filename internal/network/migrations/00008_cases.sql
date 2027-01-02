-- +goose Up
-- A case is one problem that a person asked an AI to investigate: what was consulted, the cause and the
-- suggested fix. The AI opens and concludes it. Only a person closes it.
CREATE TABLE cases (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  problem text NOT NULL CHECK (problem <> ''),
  since text NOT NULL DEFAULT '', -- when it started, in the words of the person
  status text NOT NULL DEFAULT 'investigando' CHECK (status IN ('investigando','aguardando','resolvido','descartado')),
  token_id bigint NOT NULL REFERENCES mcp_tokens(id), -- the connection that wrote last
  cause text NOT NULL DEFAULT '',
  explanation text NOT NULL DEFAULT '',
  confidence text NOT NULL DEFAULT '' CHECK (confidence IN ('','alta','media','baixa')),
  fix_commands text NOT NULL DEFAULT '',
  undo_commands text NOT NULL DEFAULT '',
  fix_notes text NOT NULL DEFAULT '',
  access_risk boolean NOT NULL DEFAULT false,
  access_risk_note text NOT NULL DEFAULT '',
  not_verified text NOT NULL DEFAULT '',
  concluded_at timestamptz,
  status_note text NOT NULL DEFAULT '', -- what the person wrote when closing it
  status_by bigint REFERENCES public.users(id),
  status_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cases_list_idx ON cases(updated_at DESC);

CREATE TABLE case_devices (
  case_id bigint NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
  device_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  PRIMARY KEY (case_id, device_id)
);
CREATE INDEX case_devices_device_idx ON case_devices(device_id);

-- Written by the server at each visit to a device, so the AI cannot claim a query it did not make.
-- The answer itself is not stored: result is the summary of the AI.
CREATE TABLE case_checks (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  case_id bigint NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
  device_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind text NOT NULL,
  target text NOT NULL DEFAULT '', -- address or interface
  failed boolean NOT NULL DEFAULT false,
  result text NOT NULL DEFAULT '',
  alert boolean NOT NULL DEFAULT false,
  at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX case_checks_case_idx ON case_checks(case_id);

-- Lines of a backup or, with base_backup_id, what changed between two versions.
CREATE TABLE case_evidences (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  case_id bigint NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
  backup_id bigint NOT NULL REFERENCES backups(id) ON DELETE CASCADE,
  base_backup_id bigint REFERENCES backups(id) ON DELETE CASCADE,
  line_start int,
  line_end int,
  note text NOT NULL DEFAULT '',
  CHECK (base_backup_id IS NOT NULL OR (line_start >= 1 AND line_end >= line_start))
);
CREATE INDEX case_evidences_case_idx ON case_evidences(case_id);

-- +goose Down
DROP TABLE case_evidences, case_checks, case_devices, cases;
