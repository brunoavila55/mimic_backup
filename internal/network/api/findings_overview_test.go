package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestFindingsFiltersPaginationStatusUndoAndExcerpts(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	ctx := context.Background()
	userID := firstUserID(t, s)

	var siteA, siteB int64
	if err := s.DB.QueryRow(ctx, `INSERT INTO sites (name) VALUES ('POP Alfa') RETURNING id`).Scan(&siteA); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(ctx, `INSERT INTO sites (name) VALUES ('POP Beta') RETURNING id`).Scan(&siteB); err != nil {
		t.Fatal(err)
	}
	var devA, devB int64
	if err := s.DB.QueryRow(ctx, `INSERT INTO devices (name, role, vendor, site_id) VALUES ('core-alfa','core','mikrotik',$1) RETURNING id`, siteA).Scan(&devA); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(ctx, `INSERT INTO devices (name, role, vendor, site_id) VALUES ('borda-beta','borda','huawei',$1) RETURNING id`, siteB).Scan(&devB); err != nil {
		t.Fatal(err)
	}

	// Build a 100-line masked_text backup to test excerpt 3-line context and 60-line cap.
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = fmt.Sprintf("config-line-%03d", i+1)
	}
	var backupID int64
	if err := s.DB.QueryRow(ctx, `
		INSERT INTO backups (device_id, version, filename, vendor, uploaded_by, sha256, original_encrypted, masked_text, line_count, mcp_liberado)
		VALUES ($1, 1, 'core.rsc', 'mikrotik', $2, '\x01', '\xdeadbeef00', $3, 100, true)
		RETURNING id
	`, devA, userID, strings.Join(lines, "\n")).Scan(&backupID); err != nil {
		t.Fatal(err)
	}

	// Insert 65 findings across severities and statuses to test cursor pagination and counts.
	sevs := []string{"critica", "alta", "media", "baixa", "info"}
	var firstFindingID int64
	baseTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 65; i++ {
		sev := sevs[i%len(sevs)]
		status := "aberto"
		dev := devA
		cat := "seguranca"
		if i == 64 {
			status = "resolvido"
			dev = devB
			cat = "roteamento"
		}
		var fid int64
		if err := s.DB.QueryRow(ctx, `
			INSERT INTO findings (fingerprint, check_id, title, description, severity, category, confidence, status, created_at, updated_at)
			VALUES ($1, 'CHK-001', $2, 'desc', $3, $4, 'alta', $5, $6, $6)
			RETURNING id
		`, fmt.Sprintf("fp-%03d", i), fmt.Sprintf("Achado %03d", i), sev, cat, status, baseTime.Add(time.Duration(i)*time.Minute)).Scan(&fid); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.Exec(ctx, `INSERT INTO finding_devices (finding_id, device_id) VALUES ($1, $2)`, fid, dev); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstFindingID = fid
		}
	}

	// Add two config evidences (small range + huge 80-line range) and one log evidence to firstFindingID.
	if _, err := s.DB.Exec(ctx, `
		INSERT INTO finding_evidences (finding_id, kind, backup_id, line_start, line_end, note)
		VALUES
			($1, 'config', $2, 10, 12, 'trecho curto'),
			($1, 'config', $2, 10, 90, 'trecho longo')
	`, firstFindingID, backupID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `
		INSERT INTO finding_evidences (finding_id, kind, device_id, log_copy, note)
		VALUES ($1, 'log', $2, '[{"at":"2026-06-01T12:00:00Z","severity":"error","message":"bgp down"}]'::jsonb, 'evento')
	`, firstFindingID, devA); err != nil {
		t.Fatal(err)
	}

	// Paginate all 65 findings: page 1 (50) + page 2 (15) with zero duplicates.
	seen := map[int64]bool{}
	cursor := ""
	page := 0
	for {
		path := "/api/findings"
		if cursor != "" {
			path += "?cursor=" + url.QueryEscape(cursor)
		}
		res := c.do("GET", path, "")
		if res.Code != http.StatusOK {
			t.Fatalf("list findings page %d: %d %s", page, res.Code, res.Body)
		}
		var out struct {
			Items      []findingJSON      `json:"items"`
			NextCursor *string            `json:"next_cursor"`
			Total      int32              `json:"total"`
			Counts     severityCountsJSON `json:"counts"`
		}
		mustDecodeJSON(t, res.Body.Bytes(), &out)
		if out.Total != 65 {
			t.Fatalf("expected total 65, got %d", out.Total)
		}
		for _, f := range out.Items {
			if seen[f.ID] {
				t.Fatalf("duplicate finding id %d across pages", f.ID)
			}
			seen[f.ID] = true
		}
		if out.NextCursor == nil {
			break
		}
		cursor = *out.NextCursor
		page++
		if page > 5 {
			t.Fatal("too many pages")
		}
	}
	if len(seen) != 65 {
		t.Fatalf("expected 65 unique findings across pages, got %d", len(seen))
	}

	// Filter by severity=critica & status=aberto: counts MUST ignore only severity filter!
	res := c.do("GET", fmt.Sprintf("/api/findings?severity=critica&status=aberto&site_id=%d", siteA), "")
	if res.Code != http.StatusOK {
		t.Fatalf("filtered findings: %d %s", res.Code, res.Body)
	}
	var filtered struct {
		Items  []findingJSON      `json:"items"`
		Total  int32              `json:"total"`
		Counts severityCountsJSON `json:"counts"`
	}
	mustDecodeJSON(t, res.Body.Bytes(), &filtered)
	if filtered.Total != 13 || len(filtered.Items) != 13 {
		t.Fatalf("expected 13 critica open findings in siteA, got total=%d len=%d", filtered.Total, len(filtered.Items))
	}
	if filtered.Counts.Critica != 13 || filtered.Counts.Alta != 13 || filtered.Counts.Media != 13 || filtered.Counts.Baixa != 13 || filtered.Counts.Info != 12 {
		t.Fatalf("counts should reflect all severities for status=aberto & siteA: %+v", filtered.Counts)
	}

	// Verify GET /findings/{id} excerpts (3 lines context, max 60 lines) and no original_encrypted.
	res = c.do("GET", fmt.Sprintf("/api/findings/%d", firstFindingID), "")
	if res.Code != http.StatusOK {
		t.Fatalf("get finding: %d %s", res.Code, res.Body)
	}
	if strings.Contains(res.Body.String(), "original_encrypted") || strings.Contains(res.Body.String(), "deadbeef") {
		t.Fatalf("original_encrypted leaked in finding detail")
	}
	var detail struct {
		Evidences []struct {
			Kind      string             `json:"kind"`
			IsCurrent bool               `json:"is_current"`
			Excerpt   *configExcerptJSON `json:"excerpt"`
			Records   []logRecordJSON    `json:"records"`
		} `json:"evidences"`
	}
	mustDecodeJSON(t, res.Body.Bytes(), &detail)
	if len(detail.Evidences) != 3 {
		t.Fatalf("expected 3 evidences, got %d", len(detail.Evidences))
	}
	// Short range 10..12 -> 7..15 (9 lines).
	ev0 := detail.Evidences[0]
	if !ev0.IsCurrent || ev0.Excerpt == nil || ev0.Excerpt.From != 7 || len(ev0.Excerpt.Lines) != 9 || ev0.Excerpt.Lines[0] != "config-line-007" || ev0.Excerpt.Lines[8] != "config-line-015" {
		t.Fatalf("unexpected short excerpt: %+v", ev0)
	}
	// Long range 10..90 -> starts at 7, capped at 60 lines (7..66).
	ev1 := detail.Evidences[1]
	if ev1.Excerpt == nil || ev1.Excerpt.From != 7 || len(ev1.Excerpt.Lines) != 60 || ev1.Excerpt.Lines[59] != "config-line-066" {
		t.Fatalf("unexpected capped excerpt: from=%d len=%d", ev1.Excerpt.From, len(ev1.Excerpt.Lines))
	}
	// Log evidence.
	if detail.Evidences[2].Kind != "log" || len(detail.Evidences[2].Records) != 1 {
		t.Fatalf("unexpected log evidence: %+v", detail.Evidences[2])
	}

	// Status change: falso_positivo without reason -> 422.
	if res = c.do("POST", fmt.Sprintf("/api/findings/%d/status", firstFindingID), `{"status":"falso_positivo"}`); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when reason missing, got %d %s", res.Code, res.Body)
	}
	// Status change with reason -> stores previous_status, status_reason, status_by_name, status_at.
	res = c.do("POST", fmt.Sprintf("/api/findings/%d/status", firstFindingID), `{"status":"risco_aceito","reason":"Acesso interno via VPN"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("set status: %d %s", res.Code, res.Body)
	}
	var updated findingDetailJSON
	mustDecodeJSON(t, res.Body.Bytes(), &updated)
	if updated.Status != "risco_aceito" || updated.StatusReason != "Acesso interno via VPN" ||
		updated.PreviousStatus == nil || *updated.PreviousStatus != "aberto" ||
		updated.StatusByName == nil || *updated.StatusByName != "Ana" || updated.StatusAt == nil {
		t.Fatalf("unexpected status update result: %+v", updated)
	}

	// Undo restores previous status.
	res = c.do("POST", fmt.Sprintf("/api/findings/%d/undo", firstFindingID), "")
	if res.Code != http.StatusOK {
		t.Fatalf("undo status: %d %s", res.Code, res.Body)
	}
	mustDecodeJSON(t, res.Body.Bytes(), &updated)
	if updated.Status != "aberto" || updated.PreviousStatus != nil {
		t.Fatalf("undo did not restore status: %+v", updated)
	}
	// Second undo without history -> 422.
	if res = c.do("POST", fmt.Sprintf("/api/findings/%d/undo", firstFindingID), ""); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("second undo expected 422, got %d", res.Code)
	}
}

func TestOverviewEmptyAndFilledAndGlobalSearch(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	ctx := context.Background()
	userID := firstUserID(t, s)

	// 1. Overview on empty database.
	res := c.do("GET", "/api/overview", "")
	if res.Code != http.StatusOK {
		t.Fatalf("empty overview: %d %s", res.Code, res.Body)
	}
	var emptyOV overviewJSON
	mustDecodeJSON(t, res.Body.Bytes(), &emptyOV)
	if emptyOV.Reading.Total != 0 || emptyOV.StaleTotal != 0 ||
		emptyOV.Onboarding.HasBackups || emptyOV.Onboarding.HasPrimaryPath ||
		emptyOV.Onboarding.MCPConnected || emptyOV.Onboarding.HasFindings {
		t.Fatalf("unexpected empty overview: %+v", emptyOV)
	}
	if strings.Contains(res.Body.String(), `"attention":null`) || strings.Contains(res.Body.String(), `"paths":null`) || strings.Contains(res.Body.String(), `"sites":null`) || strings.Contains(res.Body.String(), `"stale_backups":null`) {
		t.Fatalf("empty overview contains null list: %s", res.Body.String())
	}

	// 2. Seed rich dataset for overview and search.
	var siteID int64
	if err := s.DB.QueryRow(ctx, `INSERT INTO sites (name) VALUES ('POP Matriz') RETURNING id`).Scan(&siteID); err != nil {
		t.Fatal(err)
	}
	var d1, d2, d3 int64
	if err := s.DB.QueryRow(ctx, `INSERT INTO devices (name, role, vendor, model, serial, hostname, site_id) VALUES ('core-100%_sp','core','mikrotik','CCR2216','SN-9988','core-sp.local',$1) RETURNING id`, siteID).Scan(&d1); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(ctx, `INSERT INTO devices (name, role, vendor, model, hostname, site_id) VALUES ('borda-sp','borda','huawei','NE8000','borda-sp.local',$1) RETURNING id`, siteID).Scan(&d2); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(ctx, `INSERT INTO devices (name, role, vendor) VALUES ('switch-sem-local','switch','mikrotik') RETURNING id`).Scan(&d3); err != nil {
		t.Fatal(err)
	}

	// Backups: d1 stale (45 days ago, released, lido), d2 recent (released, pendente), d3 no backup.
	staleAt := time.Now().Add(-45 * 24 * time.Hour)
	var b1, b2 int64
	if err := s.DB.QueryRow(ctx, `
		INSERT INTO backups (device_id, version, filename, vendor, uploaded_by, uploaded_at, sha256, original_encrypted, masked_text, line_count, mcp_liberado)
		VALUES ($1, 1, 'd1.rsc', 'mikrotik', $2, $3, '\x01', '\x02', 'line1', 10, true) RETURNING id
	`, d1, userID, staleAt).Scan(&b1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `
		INSERT INTO reading_queue (backup_id, status, delivered) VALUES ($1, 'lido', '{[1,10]}'::int4multirange)
	`, b1); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(ctx, `
		INSERT INTO backups (device_id, version, filename, vendor, uploaded_by, sha256, original_encrypted, masked_text, line_count, mcp_liberado)
		VALUES ($1, 1, 'd2.cfg', 'huawei', $2, '\x01', '\x02', 'line1', 10, true) RETURNING id
	`, d2, userID).Scan(&b2); err != nil {
		t.Fatal(err)
	}

	// Inventory for IP, subnet, IPv6 subnet, and malformed IP resilience.
	if _, err := s.DB.Exec(ctx, `
		INSERT INTO inventory_items (backup_id, kind, name, attributes, line_start, line_end) VALUES
			($1, 'ip', 'link-p2p', '{"endereco":"192.0.2.1/30","interface":"sfp1"}', 5, 5),
			($1, 'ip', 'prefixo-v6', '{"endereco":"2001:db8:2::1/64","interface":"sfp2"}', 8, 8),
			($1, 'ip', 'malformado', '{"endereco":"nao-e-um-ip/99","interface":"sfp3"}', 9, 9),
			($2, 'rota', '203.0.113.0/24', '{"destino":"203.0.113.0/24"}', 12, 12)
	`, b1, b2); err != nil {
		t.Fatal(err)
	}

	// Primary path d1 -> d2.
	if res = c.do("POST", "/api/paths", fmt.Sprintf(`{"name":"Saída Principal 100%%","kind":"principal","device_ids":[%d,%d],"create_missing_links":true}`, d1, d2)); res.Code != http.StatusCreated {
		t.Fatalf("create path: %d %s", res.Code, res.Body)
	}

	// One finding shared by d1 and d2 (must count as 1 distinct open_finding on the path!), plus one resolved finding.
	var f1, f2 int64
	if err := s.DB.QueryRow(ctx, `
		INSERT INTO findings (fingerprint, title, description, severity, category, confidence, status)
		VALUES ('ov-1', 'BGP sem filtro 100%', 'desc', 'critica', 'roteamento', 'alta', 'aberto') RETURNING id
	`).Scan(&f1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO finding_devices (finding_id, device_id) VALUES ($1, $2), ($1, $3)`, f1, d1, d2); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(ctx, `
		INSERT INTO findings (fingerprint, title, description, severity, category, confidence, status)
		VALUES ('ov-2', 'Achado resolvido', 'desc', 'alta', 'seguranca', 'alta', 'resolvido') RETURNING id
	`).Scan(&f2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO finding_devices (finding_id, device_id) VALUES ($1, $2)`, f2, d2); err != nil {
		t.Fatal(err)
	}

	// Mark an MCP token as used to test onboarding.mcp_connected.
	if _, err := s.DB.Exec(ctx, `
		INSERT INTO mcp_tokens (name, token_hash, scope, created_by, last_used_at)
		VALUES ('claude', '\x1234', 'read_write', $1, now())
	`, userID); err != nil {
		t.Fatal(err)
	}

	res = c.do("GET", "/api/overview", "")
	if res.Code != http.StatusOK {
		t.Fatalf("filled overview: %d %s", res.Code, res.Body)
	}
	var ov overviewJSON
	mustDecodeJSON(t, res.Body.Bytes(), &ov)
	if len(ov.Attention) != 1 || ov.Attention[0].ID != f1 {
		t.Fatalf("unexpected attention: %+v", ov.Attention)
	}
	if ov.Counts.Critica != 1 || ov.Counts.Alta != 0 {
		t.Fatalf("resolved finding must not be counted in open counts: %+v", ov.Counts)
	}
	if ov.Reading.Total != 3 || ov.Reading.Lido != 1 || ov.Reading.Pendente != 1 || ov.Reading.SemBackup != 1 {
		t.Fatalf("unexpected reading breakdown: %+v", ov.Reading)
	}
	if len(ov.Paths) != 1 || ov.Paths[0].OpenFindings != 1 || ov.Paths[0].Unread != 1 || ov.Paths[0].WorstSeverity == nil || *ov.Paths[0].WorstSeverity != "critica" {
		t.Fatalf("unexpected overview path: %+v", ov.Paths)
	}
	if len(ov.Sites) != 2 {
		t.Fatalf("expected POP Matriz + Sem local, got %+v", ov.Sites)
	}
	if ov.StaleTotal != 1 || len(ov.StaleBackups) != 1 || ov.StaleBackups[0].Device.ID != d1 {
		t.Fatalf("unexpected stale backups: total=%d items=%+v", ov.StaleTotal, ov.StaleBackups)
	}
	if !ov.Onboarding.HasBackups || !ov.Onboarding.HasPrimaryPath || !ov.Onboarding.MCPConnected || !ov.Onboarding.HasFindings {
		t.Fatalf("expected all onboarding flags true: %+v", ov.Onboarding)
	}

	// 3. Global search: literal '%' must NOT match everything!
	res = c.do("GET", "/api/search?q="+url.QueryEscape("%"), "")
	if res.Code != http.StatusOK {
		t.Fatalf("search %%: %d %s", res.Code, res.Body)
	}
	var sr searchJSON
	mustDecodeJSON(t, res.Body.Bytes(), &sr)
	if len(sr.Devices) != 1 || sr.Devices[0].ID != d1 || len(sr.Findings) != 1 || sr.Findings[0].ID != f1 || len(sr.Paths) != 1 {
		t.Fatalf("literal %% search matched wrong items: %+v", sr)
	}

	// Search by serial number.
	res = c.do("GET", "/api/search?q=SN-9988", "")
	mustDecodeJSON(t, res.Body.Bytes(), &sr)
	if len(sr.Devices) != 1 || sr.Devices[0].ID != d1 || sr.Devices[0].Match != "SN-9988" {
		t.Fatalf("serial search failed: %+v", sr.Devices)
	}

	// Search by the address that Mimic uses to collect the device.
	if _, err := s.DB.Exec(ctx, `WITH n AS (INSERT INTO public.nodes(name, ip) VALUES ('coleta', '198.51.100.7') RETURNING id)
		UPDATE devices SET node_id = n.id FROM n WHERE devices.id = $1`, d1); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"198.51.100.7", "198.51.100"} {
		mustDecodeJSON(t, c.do("GET", "/api/search?q="+q, "").Body.Bytes(), &sr)
		if len(sr.Devices) != 1 || sr.Devices[0].ID != d1 || sr.Devices[0].Match != "198.51.100.7" {
			t.Fatalf("address search %s failed: %+v", q, sr.Devices)
		}
	}

	// Search by host IP inside a /30 subnet (192.0.2.2 is in 192.0.2.1/30) despite malformed IP row existing.
	res = c.do("GET", "/api/search?q=192.0.2.2", "")
	if res.Code != http.StatusOK {
		t.Fatalf("ip subnet search: %d %s", res.Code, res.Body)
	}
	mustDecodeJSON(t, res.Body.Bytes(), &sr)
	if len(sr.Items) != 1 || sr.Items[0].Name != "link-p2p" || sr.Items[0].LineStart != 5 {
		t.Fatalf("expected 192.0.2.2 to match 192.0.2.1/30: %+v", sr.Items)
	}

	// Search by IPv6 address inside /64 subnet.
	res = c.do("GET", "/api/search?q="+url.QueryEscape("2001:db8:2::abcd"), "")
	if res.Code != http.StatusOK {
		t.Fatalf("ipv6 subnet search: %d %s", res.Code, res.Body)
	}
	mustDecodeJSON(t, res.Body.Bytes(), &sr)
	if len(sr.Items) != 1 || sr.Items[0].Name != "prefixo-v6" {
		t.Fatalf("expected IPv6 host to match /64 subnet: %+v", sr.Items)
	}

	// Search by IP inside a route subnet 203.0.113.0/24.
	res = c.do("GET", "/api/search?q=203.0.113.77", "")
	if res.Code != http.StatusOK {
		t.Fatalf("route subnet search: %d %s", res.Code, res.Body)
	}
	mustDecodeJSON(t, res.Body.Bytes(), &sr)
	if len(sr.Items) != 1 || sr.Items[0].Name != "203.0.113.0/24" {
		t.Fatalf("expected 203.0.113.77 to match route 203.0.113.0/24: %+v", sr.Items)
	}
}
