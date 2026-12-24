package models_test

import (
	"bytes"
	"log"
	"strings"
	"testing"

	"gorm.io/gorm"

	"mimic/internal/models"
	"mimic/internal/testutil"
)

func TestDisabledRecordsStayDisabled(t *testing.T) {
	db := testutil.Database(t, &models.Credential{}, &models.AccessAgent{}, &models.BackupRoutine{}, &models.Node{}, &models.NodeBackup{}, &models.AlertRule{})
	node, routine, rule := models.Node{Name: "n"}, models.BackupRoutine{Name: "r"}, models.AlertRule{Name: "a"}
	for _, v := range []any{&node, &routine, &rule} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.First(&node, node.ID)
	db.First(&routine, routine.ID)
	db.First(&rule, rule.ID)
	if node.Enabled || routine.Enabled || rule.Enabled {
		t.Fatal("a disabled record was stored as enabled")
	}
}

func TestLoggerHidesValues(t *testing.T) {
	db := testutil.Database(t, &models.SystemLog{})
	var out bytes.Buffer
	db = db.Session(&gorm.Session{Logger: models.NewLogger(log.New(&out, "", 0))})
	if err := db.Create(&models.SystemLog{Details: "PlantedSecret\x00"}).Error; err == nil {
		t.Fatal("expected an error")
	}
	if out.Len() == 0 || strings.Contains(out.String(), "PlantedSecret") {
		t.Fatalf("log: %s", out.String())
	}
}
