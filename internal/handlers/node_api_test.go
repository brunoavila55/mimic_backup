package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"mimic/internal/models"
	"mimic/internal/testutil"
)

// The React form uses the same rules as the page, and answers JSON.
func TestNodeFormOverAPI(t *testing.T) {
	db := testutil.Database(t, &models.Node{}, &models.BackupRoutine{}, &models.Credential{}, &models.AccessAgent{}, &models.SystemLog{})
	h := &FormHandler{DB: db}
	app := fiber.New()
	app.Get("/api/v1/nodes/options", h.NodeOptions)
	app.Post("/api/v1/nodes", h.SaveNode)
	app.Post("/api/v1/nodes/import", h.ImportNodesCSV)
	app.Post("/api/v1/nodes/:id", h.SaveNode)
	cred := models.Credential{Name: "Backup", Username: "leitura", Password: "cifra-que-nao-sai"}
	if err := db.Create(&cred).Error; err != nil {
		t.Fatal(err)
	}
	send := func(method, path string, fields map[string]string, csv string) (int, string) {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for k, v := range fields {
			_ = form.WriteField(k, v)
		}
		if csv != "" {
			w, _ := form.CreateFormFile("csv_file", "a.csv")
			_, _ = io.WriteString(w, csv)
		}
		_ = form.Close()
		r := httptest.NewRequest(method, path, &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		resp, err := app.Test(r, 10_000)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(out)
	}

	if code, body := send("POST", "/api/v1/nodes", map[string]string{"name": "R1", "vendor": "mikrotik"}, ""); code != 400 || !strings.Contains(body, "Informe o nome e o IP") {
		t.Fatalf("without ip: %d %s", code, body)
	}
	code, body := send("POST", "/api/v1/nodes", map[string]string{"name": "R1", "vendor": "mikrotik", "ip": "192.0.2.1", "credential_id": "1", "enabled": "on"}, "")
	var saved struct{ Data struct{ ID uint } }
	if json.Unmarshal([]byte(body), &saved) != nil || code != 200 || saved.Data.ID == 0 {
		t.Fatalf("create: %d %s", code, body)
	}
	if code, body = send("GET", "/api/v1/nodes/options", nil, ""); code != 200 || !strings.Contains(body, `"name":"Backup"`) || !strings.Contains(body, `"node_count":1`) || strings.Contains(body, "cifra") {
		t.Fatalf("options: %d %s", code, body)
	}
	code, body = send("POST", "/api/v1/nodes/import", nil, "name,vendor,ip\nR2,mikrotik,192.0.2.2\nR3,marca-x,192.0.2.3\n")
	if code != 200 || !strings.Contains(body, "1 equipamentos importados") || !strings.Contains(body, "marca-x") {
		t.Fatalf("import: %d %s", code, body)
	}
}
