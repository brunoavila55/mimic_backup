-- +goose Up
-- Off until a person turns it on: the AI writes read commands for this device. Mimic checks each one.
ALTER TABLE devices ADD COLUMN live_query boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE devices DROP COLUMN live_query;
