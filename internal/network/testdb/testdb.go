// Package testdb gives each integration test its own migrated PostgreSQL database.
package testdb

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/store"
)

// mimicTables are the columns of Mimic's own tables that this module reads.
const mimicTables = `
CREATE TABLE users (id bigserial PRIMARY KEY, username text, role text NOT NULL DEFAULT 'Administrator', deleted_at timestamptz);
CREATE TABLE nodes (id bigserial PRIMARY KEY, name text, vendor text, "group" text, device_model text, os_version text, serial text, enabled boolean DEFAULT true, ip text, port bigint DEFAULT 22, last_status text DEFAULT 'never', last_error text, last_backup_at timestamptz, next_backup_at timestamptz, alert_snooze_until timestamptz, tags text, ai_visible boolean NOT NULL DEFAULT true, deleted_at timestamptz);
CREATE TABLE node_backups (id bigserial PRIMARY KEY, node_id bigint, config text, status text, diff_additions bigint DEFAULT 0, diff_deletions bigint DEFAULT 0, created_at timestamptz DEFAULT now(), deleted_at timestamptz);`

// New returns a pool on a fresh database, dropped when the test ends.
// It skips the test when TEST_DATABASE_URL is not set (see make test-int).
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set; run make test-int")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	var name string
	if err := admin.QueryRow(ctx, "SELECT 'test_' || replace(gen_random_uuid()::text, '-', '')").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	host, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	_, err = host.Exec(ctx, mimicTables)
	_ = host.Close(ctx)
	if err != nil {
		t.Fatalf("create Mimic tables: %v", err)
	}
	if err := store.Migrate(ctx, u.String()); err != nil {
		t.Fatal(err)
	}
	// Most tests are about what the AI reads, so what they insert by hand is shown to it.
	if host, err = pgx.Connect(ctx, u.String()); err != nil {
		t.Fatal(err)
	}
	_, err = host.Exec(ctx, "ALTER TABLE network.devices ALTER COLUMN ai_visible SET DEFAULT true")
	_ = host.Close(ctx)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		if _, err := admin.Exec(ctx, fmt.Sprintf("DROP DATABASE %s WITH (FORCE)", strings.TrimSpace(name))); err != nil {
			t.Logf("drop database: %v", err)
		}
		_ = admin.Close(ctx)
	})
	return db
}
