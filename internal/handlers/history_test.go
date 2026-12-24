package handlers

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"mimic/internal/access"
	"mimic/internal/models"
	"mimic/internal/testutil"

	"github.com/gofiber/fiber/v2"
)

func getJSON(t *testing.T, app *fiber.App, path string, wantStatus int, dst any) {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest("GET", path, nil), 10_000)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s: status %d, want %d", path, resp.StatusCode, wantStatus)
	}
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		t.Fatal(err)
	}
}

func TestFailuresNeverHideVersionsNorLookLikeChanges(t *testing.T) {
	db := testutil.Database(t, &models.Node{}, &models.NodeBackup{}, &models.Credential{}, &models.BackupRoutine{}, &models.AccessAgent{})
	node := models.Node{Name: "core-01"}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-100 * time.Hour)
	backups := []models.NodeBackup{{NodeID: node.ID, Version: 1, Status: "success", Config: "hostname core-01", CreatedAt: start}}
	for i := range maxHistoryFailures + 10 {
		backups = append(backups, models.NodeBackup{NodeID: node.ID, Version: 1, Status: "error", Error: "timeout", CreatedAt: start.Add(time.Duration(i+1) * time.Hour)})
	}
	if err := db.Create(&backups).Error; err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	h := &APIHandler{DB: db}
	app.Get("/nodes/:id", h.Node)
	app.Get("/backups/:id/diff", h.BackupDiff)

	var history struct {
		Data struct {
			Backups []apiBackupDTO `json:"backups"`
		} `json:"data"`
	}
	getJSON(t, app, fmt.Sprintf("/nodes/%d", node.ID), 200, &history)
	got := history.Data.Backups
	if len(got) != maxHistoryFailures+1 || got[len(got)-1].Status != "success" {
		t.Fatalf("got %d items, last %q: the version was hidden by failures", len(got), got[len(got)-1].Status)
	}

	var failure apiErrorEnvelope
	getJSON(t, app, fmt.Sprintf("/backups/%d/diff", got[0].ID), 409, &failure)
	if failure.Error.Code != "backup_failed" {
		t.Fatalf("code %q", failure.Error.Code)
	}
}

func TestDashboardActivityNeedsAudit(t *testing.T) {
	db := testutil.Database(t, &models.Node{}, &models.NodeBackup{}, &models.Credential{}, &models.BackupRoutine{}, &models.AccessAgent{}, &models.SystemLog{}, &models.SftpSettings{})
	if err := db.Create(&models.SystemLog{Level: "info", Category: "auth", Message: "Usuário entrou"}).Error; err != nil {
		t.Fatal(err)
	}
	// Weekly: read three days ago, next one still ahead.
	last, next := time.Now().Add(-72*time.Hour), time.Now().Add(96*time.Hour)
	if err := db.Create(&models.Node{Name: "weekly", Enabled: true, LastStatus: "success", LastBackupAt: &last, NextBackupAt: &next}).Error; err != nil {
		t.Fatal(err)
	}
	for role, want := range map[string]int{access.RoleViewer: 0, access.RoleOperator: 0, access.RoleAuditor: 1, access.RoleAdministrator: 1} {
		app := fiber.New()
		app.Get("/", func(c *fiber.Ctx) error { c.Locals("role", role); return c.Next() }, (&APIHandler{DB: db}).Dashboard)
		var out struct {
			Data apiDashboardDTO `json:"data"`
		}
		getJSON(t, app, "/", 200, &out)
		if len(out.Data.RecentActivity) != want {
			t.Errorf("%s sees %d log entries, want %d", role, len(out.Data.RecentActivity), want)
		}
		if out.Data.Stats.HealthyNodes != 1 || out.Data.Stats.AttentionNodes != 0 {
			t.Errorf("a weekly backup on schedule counts as late: %+v", out.Data.Stats)
		}
	}
}
