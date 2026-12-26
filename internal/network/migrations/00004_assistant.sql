-- +goose Up
-- The chat inside Mimic. It has its own API key and shares nothing with the AI connections (mcp_tokens).
CREATE TABLE assistant_settings (
  id boolean PRIMARY KEY DEFAULT true CHECK (id), -- one row at most
  api_key_encrypted text NOT NULL,
  model text NOT NULL,
  updated_by bigint NOT NULL REFERENCES public.users(id),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE assistant_settings;
