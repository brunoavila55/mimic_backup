package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func mustDecodeJSON(t *testing.T, body []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(body, dst); err != nil {
		t.Fatalf("decode json: %v\nbody: %s", err, string(body))
	}
}

func firstUserID(t *testing.T, s *Server) int64 {
	t.Helper()
	var id int64
	if err := s.DB.QueryRow(context.Background(), `SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestDevicesSitesBackupsInventoryAndReadingStates(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	ctx := context.Background()
	userID := firstUserID(t, s)

	// Empty lists are [] never null.
	res := c.do("GET", "/api/devices", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"items":[]`) {
		t.Fatalf("empty devices: %d %s", res.Code, res.Body)
	}

	// Create site and check duplicate returns 409.
	res = c.do("POST", "/api/sites", `{"name":"POP Centro"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create site: %d %s", res.Code, res.Body)
	}
	var site siteJSON
	mustDecodeJSON(t, res.Body.Bytes(), &site)

	if res = c.do("POST", "/api/sites", `{"name":"pop centro"}`); res.Code != http.StatusConflict {
		t.Fatalf("duplicate site expected 409, got %d %s", res.Code, res.Body)
	}

	// Create device without backup -> reading=sem_backup, coverage=0.
	res = c.do("POST", "/api/devices", fmt.Sprintf(`{"name":"core-centro","role":"core","vendor":"mikrotik","model":"CCR2116","site_id":%d,"ai_visible":true}`, site.ID))
	if res.Code != http.StatusCreated {
		t.Fatalf("create device: %d %s", res.Code, res.Body)
	}
	var dev1 deviceJSON
	mustDecodeJSON(t, res.Body.Bytes(), &dev1)
	if dev1.Reading != "sem_backup" || dev1.Coverage != 0 || dev1.SiteID == nil || *dev1.SiteID != site.ID {
		t.Fatalf("unexpected device without backup: %+v", dev1)
	}

	// Validation errors return 422.
	if res = c.do("POST", "/api/devices", `{"name":"","role":"core"}`); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty name expected 422, got %d", res.Code)
	}
	if res = c.do("POST", "/api/devices", `{"name":"x","role":"invalida","ai_visible":true}`); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid role expected 422, got %d", res.Code)
	}

	// Create second device with unreleased backup -> aguardando_liberacao.
	res = c.do("POST", "/api/devices", `{"name":"borda-sul","role":"borda","vendor":"huawei","ai_visible":true}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create dev2: %d %s", res.Code, res.Body)
	}
	var dev2 deviceJSON
	mustDecodeJSON(t, res.Body.Bytes(), &dev2)

	var b2ID int64
	if err := s.DB.QueryRow(ctx, `
		INSERT INTO backups (device_id, version, filename, vendor, hostname, uploaded_by, sha256, original_encrypted, masked_text, line_count, mcp_liberado)
		VALUES ($1, 1, 'borda.cfg', 'huawei', 'borda-sul', $2, '\x01', '\xdeadbeef', 'sysname borda-sul', 1, false)
		RETURNING id
	`, dev2.ID, userID).Scan(&b2ID); err != nil {
		t.Fatal(err)
	}

	// Insert v1 + v2 (released) on dev1 with partial reading queue coverage (50 of 200 lines = 25%).
	var b1Old, b1Cur int64
	if err := s.DB.QueryRow(ctx, `
		INSERT INTO backups (device_id, version, filename, vendor, hostname, uploaded_by, sha256, original_encrypted, masked_text, line_count, mcp_liberado, released_by, released_at)
		VALUES ($1, 1, 'core-v1.rsc', 'mikrotik', 'core-centro', $2, '\x01', '\xbeef', 'line1', 1, true, $2, now())
		RETURNING id
	`, dev1.ID, userID).Scan(&b1Old); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(ctx, `
		INSERT INTO backups (device_id, version, filename, vendor, hostname, uploaded_by, sha256, original_encrypted, masked_text, line_count, mcp_liberado, released_by, released_at)
		VALUES ($1, 2, 'core-v2.rsc', 'mikrotik', 'core-centro', $2, '\x02', '\xcafe', 'line1\nline2', 200, true, $2, now())
		RETURNING id
	`, dev1.ID, userID).Scan(&b1Cur); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `
		INSERT INTO reading_queue (backup_id, status, delivered)
		VALUES ($1, 'parcial', '{[1,30], [101,120]}'::int4multirange)
	`, b1Cur); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `
		INSERT INTO inventory_items (backup_id, kind, name, attributes, line_start, line_end)
		VALUES
			($1, 'interface', 'sfp-sfpplus1', '{"descricao":"Uplink"}', 1, 1),
			($1, 'ip', 'ip-uplink', '{"endereco":"192.0.2.1/30","interface":"sfp-sfpplus2"}', 2, 2)
	`, b1Cur); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `
		INSERT INTO device_addresses (address, device_id) VALUES ('192.0.2.10', $1)
	`, dev1.ID); err != nil {
		t.Fatal(err)
	}

	// Verify GET /devices/{id} coverage (30 + 20 = 50 / 200 = 25%), reading=parcial, addresses.
	res = c.do("GET", fmt.Sprintf("/api/devices/%d", dev1.ID), "")
	if res.Code != http.StatusOK {
		t.Fatalf("get device: %d %s", res.Code, res.Body)
	}
	var detail deviceDetailJSON
	mustDecodeJSON(t, res.Body.Bytes(), &detail)
	if detail.Reading != "parcial" || detail.Coverage != 25 || len(detail.Addresses) != 1 || detail.Addresses[0] != "192.0.2.10" {
		t.Fatalf("unexpected device detail: %+v", detail)
	}

	// Verify GET /devices?reading=aguardando_liberacao returns only dev2.
	res = c.do("GET", "/api/devices?reading=aguardando_liberacao", "")
	if res.Code != http.StatusOK {
		t.Fatalf("filter reading: %d %s", res.Code, res.Body)
	}
	var listRes struct {
		Items []deviceJSON `json:"items"`
	}
	mustDecodeJSON(t, res.Body.Bytes(), &listRes)
	if len(listRes.Items) != 1 || listRes.Items[0].ID != dev2.ID {
		t.Fatalf("expected only dev2, got %+v", listRes.Items)
	}

	// Verify GET /devices/{id}/backups newest first and never exposes original_encrypted.
	res = c.do("GET", fmt.Sprintf("/api/devices/%d/backups", dev1.ID), "")
	if res.Code != http.StatusOK {
		t.Fatalf("device backups: %d %s", res.Code, res.Body)
	}
	if strings.Contains(res.Body.String(), "original_encrypted") {
		t.Fatalf("original_encrypted leaked in backups response")
	}
	var bRes struct {
		Items []backupSummaryJSON `json:"items"`
	}
	mustDecodeJSON(t, res.Body.Bytes(), &bRes)
	if len(bRes.Items) != 2 || bRes.Items[0].ID != b1Cur || bRes.Items[1].ID != b1Old {
		t.Fatalf("unexpected backups order: %+v", bRes.Items)
	}

	// Verify GET /devices/{id}/inventory and /interfaces.
	res = c.do("GET", fmt.Sprintf("/api/devices/%d/inventory?kind=ip", dev1.ID), "")
	if res.Code != http.StatusOK {
		t.Fatalf("inventory: %d %s", res.Code, res.Body)
	}
	var invRes struct {
		BackupID *int64              `json:"backup_id"`
		Items    []inventoryItemJSON `json:"items"`
	}
	mustDecodeJSON(t, res.Body.Bytes(), &invRes)
	if invRes.BackupID == nil || *invRes.BackupID != b1Cur || len(invRes.Items) != 1 || invRes.Items[0].Kind != "ip" {
		t.Fatalf("unexpected inventory: %+v", invRes)
	}

	res = c.do("GET", fmt.Sprintf("/api/devices/%d/interfaces", dev1.ID), "")
	if res.Code != http.StatusOK {
		t.Fatalf("interfaces: %d %s", res.Code, res.Body)
	}
	var ifRes struct {
		Items []string `json:"items"`
	}
	mustDecodeJSON(t, res.Body.Bytes(), &ifRes)
	if len(ifRes.Items) != 2 || ifRes.Items[0] != "sfp-sfpplus1" || ifRes.Items[1] != "sfp-sfpplus2" {
		t.Fatalf("unexpected interfaces: %+v", ifRes.Items)
	}

	// PATCH device clearing site_id to null and changing role.
	res = c.do("PATCH", fmt.Sprintf("/api/devices/%d", dev1.ID), `{"role":"bng","site_id":null}`)
	if res.Code != http.StatusOK {
		t.Fatalf("patch device: %d %s", res.Code, res.Body)
	}
	mustDecodeJSON(t, res.Body.Bytes(), &dev1)
	if dev1.Role != "bng" || dev1.SiteID != nil || dev1.SiteName != nil {
		t.Fatalf("expected updated role and null site_id: %+v", dev1)
	}

	// PATCH and DELETE site.
	res = c.do("PATCH", fmt.Sprintf("/api/sites/%d", site.ID), `{"name":"POP Norte"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("patch site: %d %s", res.Code, res.Body)
	}
	if res = c.do("DELETE", fmt.Sprintf("/api/sites/%d", site.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete site: %d %s", res.Code, res.Body)
	}
	if res = c.do("DELETE", fmt.Sprintf("/api/devices/%d", dev2.ID), ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete device: %d %s", res.Code, res.Body)
	}
}

func TestTopologyHTTPRoutesAnd300DeviceMapPerformance(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	ctx := context.Background()
	userID := firstUserID(t, s)

	// Create 3 devices (one without backup, two with released backups for Suggest).
	var d1, d2, d3 deviceJSON
	for i, spec := range []struct {
		dst  *deviceJSON
		body string
	}{
		{&d1, `{"name":"core-a","role":"core","vendor":"mikrotik"}`},
		{&d2, `{"name":"borda-b","role":"borda","vendor":"mikrotik"}`},
		{&d3, `{"name":"operadora-c","role":"outro"}`},
	} {
		res := c.do("POST", "/api/devices", spec.body)
		if res.Code != http.StatusCreated {
			t.Fatalf("create dev %d: %d %s", i, res.Code, res.Body)
		}
		mustDecodeJSON(t, res.Body.Bytes(), spec.dst)
	}

	// Same device -> 422 mesmo_equipamento.
	res := c.do("POST", "/api/links", fmt.Sprintf(`{"device_a_id":%d,"device_b_id":%d}`, d1.ID, d1.ID))
	if res.Code != http.StatusUnprocessableEntity || !strings.Contains(res.Body.String(), "mesmo_equipamento") {
		t.Fatalf("expected 422 mesmo_equipamento, got %d %s", res.Code, res.Body)
	}

	// Create B->A link, verify canonical A->B with swapped interfaces.
	res = c.do("POST", "/api/links", fmt.Sprintf(
		`{"device_a_id":%d,"device_b_id":%d,"interface_a":" e2 ","interface_b":" e1 ","kind":"fibra","capacity_mbps":10000}`,
		d2.ID, d1.ID,
	))
	if res.Code != http.StatusCreated {
		t.Fatalf("create link: %d %s", res.Code, res.Body)
	}
	var link1 linkJSON
	mustDecodeJSON(t, res.Body.Bytes(), &link1)
	if link1.DeviceA.ID != d1.ID || link1.DeviceB.ID != d2.ID || link1.InterfaceA != "e1" || link1.InterfaceB != "e2" {
		t.Fatalf("unexpected canonical link: %+v", link1)
	}

	// Duplicate A->B returns 409 ligacao_repetida.
	res = c.do("POST", "/api/links", fmt.Sprintf(
		`{"device_a_id":%d,"device_b_id":%d,"interface_a":"e1","interface_b":"e2"}`,
		d1.ID, d2.ID,
	))
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "ligacao_repetida") {
		t.Fatalf("expected 409 ligacao_repetida, got %d %s", res.Code, res.Body)
	}

	// PATCH link clearing capacity_mbps to null.
	res = c.do("PATCH", fmt.Sprintf("/api/links/%d", link1.ID), `{"capacity_mbps":null,"note":"atualizada"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("patch link: %d %s", res.Code, res.Body)
	}
	mustDecodeJSON(t, res.Body.Bytes(), &link1)
	if link1.CapacityMbps != nil || link1.Note != "atualizada" {
		t.Fatalf("patch link did not apply: %+v", link1)
	}

	// Suggest via HTTP + reject + verify rejected never returns.
	var b1, b2 int64
	if err := s.DB.QueryRow(ctx, `
		INSERT INTO backups (device_id, version, filename, vendor, uploaded_by, sha256, original_encrypted, masked_text, line_count, mcp_liberado)
		VALUES ($1, 1, 'a.rsc', 'mikrotik', $2, '\x01', '\x02', 'x', 1, true) RETURNING id
	`, d1.ID, userID).Scan(&b1); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(ctx, `
		INSERT INTO backups (device_id, version, filename, vendor, uploaded_by, sha256, original_encrypted, masked_text, line_count, mcp_liberado)
		VALUES ($1, 1, 'b.rsc', 'mikrotik', $2, '\x01', '\x02', 'x', 1, true) RETURNING id
	`, d2.ID, userID).Scan(&b2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `
		INSERT INTO inventory_items (backup_id, kind, name, attributes, line_start, line_end) VALUES
			($1, 'ip', 'p2p', '{"endereco":"198.51.100.1/30","interface":"sfp9"}', 1, 1),
			($2, 'ip', 'p2p', '{"endereco":"198.51.100.2/30","interface":"sfp9"}', 1, 1)
	`, b1, b2); err != nil {
		t.Fatal(err)
	}
	res = c.do("POST", "/api/links/suggest", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"created":1`) {
		t.Fatalf("suggest: %d %s", res.Code, res.Body)
	}
	res = c.do("GET", "/api/links?status=sugerida", "")
	var sugRes struct {
		Items []linkJSON `json:"items"`
	}
	mustDecodeJSON(t, res.Body.Bytes(), &sugRes)
	if len(sugRes.Items) != 1 {
		t.Fatalf("expected 1 suggestion, got %+v", sugRes.Items)
	}
	if res = c.do("POST", fmt.Sprintf("/api/links/%d/reject", sugRes.Items[0].ID), ""); res.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", res.Code, res.Body)
	}
	res = c.do("POST", "/api/links/suggest", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"created":0`) {
		t.Fatalf("rejected suggestion returned: %d %s", res.Code, res.Body)
	}

	// Path with missing link (d1 -> d2 has link1, d2 -> d3 has no link, last hop missing_link=false).
	res = c.do("POST", "/api/paths", fmt.Sprintf(
		`{"name":"Saída Principal","kind":"principal","device_ids":[%d,%d,%d],"create_missing_links":false}`,
		d1.ID, d2.ID, d3.ID,
	))
	if res.Code != http.StatusCreated {
		t.Fatalf("create path: %d %s", res.Code, res.Body)
	}
	var path1 pathJSON
	mustDecodeJSON(t, res.Body.Bytes(), &path1)
	if len(path1.Hops) != 3 || path1.Hops[0].MissingLink || !path1.Hops[1].MissingLink || path1.Hops[2].MissingLink {
		t.Fatalf("unexpected missing_link flags: %+v", path1.Hops)
	}

	// Create second path and reorder.
	res = c.do("POST", "/api/paths", fmt.Sprintf(
		`{"name":"Saída 2","kind":"principal","device_ids":[%d,%d],"create_missing_links":true}`,
		d2.ID, d3.ID,
	))
	if res.Code != http.StatusCreated {
		t.Fatalf("create path2: %d %s", res.Code, res.Body)
	}
	var path2 pathJSON
	mustDecodeJSON(t, res.Body.Bytes(), &path2)
	if res = c.do("POST", "/api/paths/order", fmt.Sprintf(`{"ids":[%d,%d]}`, path2.ID, path1.ID)); res.Code != http.StatusNoContent {
		t.Fatalf("reorder paths: %d %s", res.Code, res.Body)
	}
	res = c.do("GET", "/api/paths", "")
	var pathsRes struct {
		Items []pathJSON `json:"items"`
	}
	mustDecodeJSON(t, res.Body.Bytes(), &pathsRes)
	if len(pathsRes.Items) != 2 || pathsRes.Items[0].ID != path2.ID || pathsRes.Items[1].ID != path1.ID {
		t.Fatalf("unexpected paths order: %+v", pathsRes.Items)
	}

	// 300 devices with 600 links performance check (< 1s generous bound).
	var bulkDevIDs []int64
	for i := 1; i <= 297; i++ {
		var id int64
		if err := s.DB.QueryRow(ctx,
			`INSERT INTO devices (name, role, vendor) VALUES ($1, 'acesso', 'mikrotik') RETURNING id`,
			fmt.Sprintf("dev-bulk-%03d", i),
		).Scan(&id); err != nil {
			t.Fatal(err)
		}
		bulkDevIDs = append(bulkDevIDs, id)
	}
	allDevs := append([]int64{d1.ID, d2.ID, d3.ID}, bulkDevIDs...)
	insertedLinks := 0
	for step := 1; step <= 3 && insertedLinks < 600; step++ {
		for i := 0; i < len(allDevs) && insertedLinks < 600; i++ {
			a, b := allDevs[i], allDevs[(i+step)%len(allDevs)]
			if a > b {
				a, b = b, a
			}
			tag, err := s.DB.Exec(ctx, `
				INSERT INTO links (device_a_id, interface_a, device_b_id, interface_b, kind, role, origin, status)
				VALUES ($1, $2, $3, $4, 'fibra', 'principal', 'usuario', 'confirmada')
				ON CONFLICT DO NOTHING
			`, a, fmt.Sprintf("sfp-%d", step), b, fmt.Sprintf("sfp-%d", step))
			if err != nil {
				t.Fatal(err)
			}
			insertedLinks += int(tag.RowsAffected())
		}
	}

	start := time.Now()
	res = c.do("GET", "/api/map", "")
	elapsed := time.Since(start)
	if res.Code != http.StatusOK {
		t.Fatalf("GET /api/map: %d %s", res.Code, res.Body)
	}
	if elapsed > time.Second {
		t.Fatalf("GET /api/map with 300 devices and 600 links took too long: %v", elapsed)
	}
	var m mapJSON
	mustDecodeJSON(t, res.Body.Bytes(), &m)
	if len(m.Devices) != 300 || len(m.Links) < 600 {
		t.Fatalf("unexpected map counts: devices=%d links=%d", len(m.Devices), len(m.Links))
	}
}
