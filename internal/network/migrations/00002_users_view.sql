-- +goose Up
-- Mimic owns the accounts. Queries read them through this view (sqlc sees sqlc_schema.sql instead).
CREATE VIEW users AS
SELECT id, username, username AS name, role, deleted_at AS disabled_at FROM public.users;

-- +goose Down
DROP VIEW users;
