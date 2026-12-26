-- +goose Up
-- The chat answers with the model of llm_settings and has no key of its own anymore.
DROP TABLE assistant_settings;

-- +goose Down
CREATE TABLE assistant_settings (
  id boolean PRIMARY KEY DEFAULT true CHECK (id),
  api_key_encrypted text NOT NULL,
  model text NOT NULL,
  updated_by bigint NOT NULL REFERENCES public.users(id),
  updated_at timestamptz NOT NULL DEFAULT now()
);
