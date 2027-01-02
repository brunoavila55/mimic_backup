-- +goose Up
-- Mimic has no model of its own anymore: Claude and ChatGPT do this work through the MCP.
-- This also deletes the stored key.
DROP TABLE llm_settings;
ALTER TABLE ipam_labels DROP CONSTRAINT ipam_labels_origin_check;
UPDATE ipam_labels SET origin = 'ia' WHERE origin = 'llm';
ALTER TABLE ipam_labels ADD CONSTRAINT ipam_labels_origin_check CHECK (origin IN ('usuario','ia'));

-- +goose Down
ALTER TABLE ipam_labels DROP CONSTRAINT ipam_labels_origin_check;
UPDATE ipam_labels SET origin = 'llm' WHERE origin = 'ia';
ALTER TABLE ipam_labels ADD CONSTRAINT ipam_labels_origin_check CHECK (origin IN ('usuario','llm'));
CREATE TABLE llm_settings (
  only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
  provider text NOT NULL CHECK (provider IN ('selfhost','cloudflare')),
  base_url text NOT NULL DEFAULT '',
  account_id text NOT NULL DEFAULT '',
  model text NOT NULL CHECK (model <> ''),
  key_encrypted text NOT NULL DEFAULT '',
  updated_at timestamptz NOT NULL DEFAULT now()
);
