package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"mimic/internal/network/backup"
)

func TestNewDevicesWaitToBeShownToAI(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	device := func(method, path, body string) (d deviceJSON) {
		t.Helper()
		r := c.do(method, path, body)
		if r.Code >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body)
		}
		mustDecodeJSON(t, r.Body.Bytes(), &d)
		return
	}
	count := func(sql string) (n int) {
		t.Helper()
		if err := s.DB.QueryRow(t.Context(), sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	pending := func() bool {
		return strings.Contains(c.do("GET", "/api/backups/pending", "").Body.String(), "cliente-1")
	}

	d := device("POST", "/api/devices", `{"name":"cliente-1","vendor":"mikrotik"}`)
	if d.Reading != "oculto" {
		t.Fatalf("a new device starts as %s", d.Reading)
	}
	svc := backup.New(s.DB, s.Cfg.EncryptionKey, s.Cfg.RedactionHMACKey, 1<<20)
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO vendor_approvals(vendor, approved_by) VALUES ('mikrotik', $1)`, c.user.UserID); err != nil {
		t.Fatal(err)
	}
	up, err := svc.Import(t.Context(), d.ID, "x.txt", "mikrotik", "/interface bridge\nadd name=lan\n/system identity\nset name=cliente-1\n")
	if err != nil {
		t.Fatal(err)
	}
	// The brand is approved, so only the choice of the person holds the file.
	const released = `SELECT count(*) FROM backups WHERE mcp_liberado`
	if up.Backup.Released || up.Backup.Hold != nil || pending() || count(released) != 0 {
		t.Fatalf("file of a hidden device: %+v", up.Backup)
	}
	if _, err := svc.Release(t.Context(), c.user.UserID, up.Backup.ID); err == nil || count(released) != 0 {
		t.Fatal("a hidden device had its file released")
	}

	path := fmt.Sprintf("/api/devices/%d", d.ID)
	if d = device("PATCH", path, `{"ai_visible":true}`); d.Reading != "aguardando_liberacao" || !pending() {
		t.Fatalf("shown: reading=%s", d.Reading)
	}
	if _, err := svc.Release(t.Context(), c.user.UserID, up.Backup.ID); err != nil || count(`SELECT count(*) FROM reading_queue`) != 1 {
		t.Fatalf("release after showing: %v", err)
	}
	if d = device("PATCH", path, `{"model":"hEX"}`); d.Reading != "pendente" {
		t.Fatalf("another change hid the device: %s", d.Reading)
	}
	if d = device("PATCH", path, `{"ai_visible":false}`); d.Reading != "oculto" || count(released) != 0 || count(`SELECT count(*) FROM reading_queue`) != 0 {
		t.Fatalf("hidden again: reading=%s", d.Reading)
	}
	if r := c.do("GET", "/api/devices?reading=oculto", ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "cliente-1") {
		t.Fatalf("filter: %d %s", r.Code, r.Body)
	}

	// A device created from a file waits too, with the default of the migration, which testdb changes.
	if _, err := s.DB.Exec(t.Context(), `ALTER TABLE devices ALTER COLUMN ai_visible SET DEFAULT false`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Upload(t.Context(), c.user.UserID, "novo.txt", []byte("/interface bridge\nadd name=lan\n/system identity\nset name=OUTRO-CLIENTE\n"), nil); err != nil {
		t.Fatal(err)
	}
	if count(`SELECT count(*) FROM devices WHERE NOT ai_visible`) != 2 || count(released) != 0 {
		t.Fatal("a device created from a file is shown to the AI")
	}
}
