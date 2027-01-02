package models_test

import (
	"strings"
	"testing"

	"mimic/internal/models"
	"mimic/internal/testutil"
	"mimic/pkg/crypto"
)

func TestConfigsAreEncryptedInTheDatabase(t *testing.T) {
	db := testutil.Database(t, &models.Node{}, &models.NodeBackup{})
	stored := func(id uint) (s string) {
		t.Helper()
		if err := db.Raw("SELECT config FROM node_backups WHERE id = ?", id).Scan(&s).Error; err != nil {
			t.Fatal(err)
		}
		return s
	}
	node := models.Node{Name: "core-01"}
	if err := db.Create(&node).Error; err != nil { // the first row, so its id is 1
		t.Fatal(err)
	}
	fresh := models.NodeBackup{NodeID: node.ID, Version: 1, Status: "success", Config: "password=S3nh4-nova"}
	failed := models.NodeBackup{NodeID: node.ID, Status: "error"}
	for _, b := range []*models.NodeBackup{&fresh, &failed} {
		if err := db.Create(b).Error; err != nil {
			t.Fatal(err)
		}
	}
	if s := stored(fresh.ID); !strings.HasPrefix(s, crypto.SealedPrefix) || strings.Contains(s, "S3nh4") || stored(failed.ID) != "" {
		t.Fatalf("stored %q", s)
	}

	// From an older Mimic, one of them already deleted.
	for _, sql := range []string{
		"INSERT INTO node_backups(node_id, version, status, config) VALUES (1, 2, 'success', 'password=S3nh4-velha')",
		"INSERT INTO node_backups(node_id, version, status, config, deleted_at) VALUES (1, 3, 'success', 'password=S3nh4-apagada', now())",
		"INSERT INTO node_backups(node_id, version, status, config) VALUES (1, 4, 'error', NULL)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	read := func(version int, want string) {
		t.Helper()
		var b models.NodeBackup
		if err := db.Unscoped().Where("version = ?", version).First(&b).Error; err != nil || b.Config != want {
			t.Fatalf("version %d: %q, %v", version, b.Config, err)
		}
	}
	read(2, "password=S3nh4-velha") // before the migration
	if n, err := models.SealStoredConfigs(db); err != nil || n != 2 {
		t.Fatalf("sealed %d, %v", n, err)
	}
	if n, err := models.SealStoredConfigs(db); err != nil || n != 0 {
		t.Fatalf("second run sealed %d, %v", n, err)
	}
	var plain int64
	db.Raw("SELECT count(*) FROM node_backups WHERE config LIKE '%S3nh4%'").Scan(&plain)
	if plain != 0 {
		t.Fatalf("%d configurations still readable in the database", plain)
	}
	read(1, "password=S3nh4-nova")
	read(2, "password=S3nh4-velha")
	read(3, "password=S3nh4-apagada")
	read(4, "")

	// What another key sealed is never touched, and nothing more is sealed with the current one.
	db.Exec("INSERT INTO node_backups(node_id, version, status, config) VALUES (1, 5, 'success', 'plain'), (1, 6, 'success', ?)", crypto.SealedPrefix+"b3V0cmEgY2hhdmUgcXVlIG5hbyBlIGVzdGE=")
	if n, err := models.SealStoredConfigs(db); err == nil || n != 0 {
		t.Fatalf("sealed %d with the wrong key, %v", n, err)
	}
	read(5, "plain")
}
