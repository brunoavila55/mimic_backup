package handlers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"mimic/internal/access"
	"mimic/internal/models"
	"mimic/internal/testutil"
)

func TestOnlyAdministratorsSeePasswords(t *testing.T) {
	db := testutil.Database(t, &models.Node{}, &models.NodeBackup{}, &models.SystemLog{})
	node := models.Node{Name: "core-01"}
	db.Create(&node)
	old := models.NodeBackup{NodeID: node.ID, Version: 1, Status: "success", Config: "password=S3nh4-1"}
	last := models.NodeBackup{NodeID: node.ID, Version: 2, Status: "success", Config: "password=S3nh4-2\nvlan 10"}
	db.Create(&old)
	db.Create(&last)
	hide := func(_ context.Context, s string) (string, error) {
		return strings.ReplaceAll(s, "S3nh4", "[SEGREDO]"), nil
	}
	broken := func(context.Context, string) (string, error) { return "", errors.New("no") }

	get := func(role string, hide HideSecrets, path string) (int, string) {
		t.Helper()
		app := fiber.New(fiber.Config{Views: testViews{}})
		api, pages := &APIHandler{DB: db, HideSecrets: hide}, &NodeHandler{DB: db, HideSecrets: hide}
		app.Use(func(c *fiber.Ctx) error { c.Locals("role", role); c.Locals("username", role); return c.Next() })
		app.Get("/api/compare", api.CompareBackups)
		app.Get("/api/:id", api.Backup)
		app.Get("/api/:id/diff", api.BackupDiff)
		app.Get("/page/compare", pages.CompareBackups)
		app.Get("/page/:id", pages.GetBackupContent)
		app.Get("/page/:id/diff", pages.GetBackupDiff)
		resp, err := app.Test(httptest.NewRequest("GET", path, nil), 10_000)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	records := func() (n int64) {
		db.Model(&models.SystemLog{}).Where("message = ?", "Backup aberto com as senhas").Count(&n)
		return
	}
	paths := []string{
		fmt.Sprintf("/api/%d?x=1", last.ID), fmt.Sprintf("/api/%d/diff?x=1", last.ID), fmt.Sprintf("/api/compare?left_id=%d&right_id=%d", old.ID, last.ID),
		fmt.Sprintf("/page/%d?x=1", last.ID), fmt.Sprintf("/page/%d/diff?x=1", last.ID), fmt.Sprintf("/page/compare?left_id=%d&right_id=%d", old.ID, last.ID),
	}
	for _, path := range paths {
		for _, role := range []string{access.RoleViewer, access.RoleAuditor, access.RoleOperator, access.RoleAdministrator, ""} {
			if code, body := get(role, hide, path); code != 200 || strings.Contains(body, "S3nh4") {
				t.Errorf("%s %s: %d %s", role, path, code, body)
			}
			if role == access.RoleAdministrator {
				continue
			}
			if code, body := get(role, hide, path+"&original=1"); code != 403 || strings.Contains(body, "S3nh4") {
				t.Errorf("%s %s with passwords: %d %s", role, path, code, body)
			}
		}
		for _, h := range []HideSecrets{nil, broken} {
			if code, body := get(access.RoleAdministrator, h, path); code < 400 || strings.Contains(body, "S3nh4") {
				t.Errorf("%s when it cannot hide: %d %s", path, code, body)
			}
		}
	}
	if records() != 0 {
		t.Error("a hidden or refused view is not an access to the passwords")
	}
	if code, body := get(access.RoleAdministrator, hide, paths[0]+"&original=1"); code != 200 || !strings.Contains(body, "S3nh4-2") || records() != 1 {
		t.Errorf("administrator: %d %s, %d records", code, body, records())
	}
	if err := db.Migrator().DropTable(&models.SystemLog{}); err != nil {
		t.Fatal(err)
	}
	if code, body := get(access.RoleAdministrator, hide, paths[0]+"&original=1"); code != 500 || strings.Contains(body, "S3nh4") {
		t.Errorf("shown without a record: %d %s", code, body)
	}
}
