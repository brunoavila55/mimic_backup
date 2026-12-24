package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"mimic/internal/network/backup"
	"mimic/internal/network/store"
)

const plantedPassword = "ExampleOnly9!"
const syntheticRule = "SampleOnly979"
const changedRule = "RotatedOnly876"

func (c *client) upload(name, text string, device int64) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", name)
	if err != nil {
		c.t.Error(err)
		return nil
	}
	_, _ = part.Write([]byte(text))
	if device != 0 {
		_ = mw.WriteField("device_id", strconv.FormatInt(device, 10))
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/api/backups", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return c.serve(req)
}

func noSecrets(t *testing.T, data []byte) {
	t.Helper()
	for _, s := range []string{plantedPassword, syntheticRule, changedRule, "original_encrypted", "literal_encrypted"} {
		if bytes.Contains(data, []byte(s)) {
			t.Fatal("private data in output")
		}
	}
}

func backupResponse[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	noSecrets(t, rec.Body.Bytes())
	if rec.Code != 200 {
		t.Fatalf("unexpected HTTP %d", rec.Code)
	}
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (c *client) sendBackup(name, text string) backup.UploadResult {
	c.t.Helper()
	return backupResponse[backup.UploadResult](c.t, c.upload(name, text, 0))
}

func resource(id int64, suffix string) string { return fmt.Sprintf("/api/backups/%d%s", id, suffix) }

func TestUploadAndRelease(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	const text = "# 2026-01-01 01:02:03 by RouterOS 7.16\r\n# serial number = TEST-01\r\n/system identity\r\nset name=edge-01\r\npassword=" + plantedPassword + "\r\n"
	first := c.sendBackup("edge-01.txt", text)
	if first.Outcome != "novo" || first.Backup.Released || first.Backup.Device == nil || first.Backup.LineCount != 5 || first.Backup.MaskCount != 1 || *first.Backup.Hold != "marca_nova" {
		t.Fatal("bad first version")
	}
	id := first.Backup.ID
	same := c.sendBackup("other.txt", strings.Replace(text, "01:02:03", "02:04:06", 1))
	if same.Outcome != "sem_mudanca" || same.Backup.ID != id {
		t.Fatal("date caused new version")
	}
	second := c.sendBackup("other.txt", strings.Replace(text, "edge-01", "renamed", 1))
	if second.Outcome != "nova_versao" || second.Backup.Device.ID != first.Backup.Device.ID || second.Backup.Version != 2 {
		t.Fatal("serial match")
	}
	alert := c.sendBackup("s.txt", "/system identity set name=warn\nsenha?")
	pending := backupResponse[struct{ Items []backup.Summary }](t, c.do("GET", "/api/backups/pending", ""))
	if len(pending.Items) != 3 || alert.Backup.SuspicionCount != 1 {
		t.Fatal("pending")
	}
	type releases struct {
		IDs []int64 `json:"released_ids"`
	}
	got := backupResponse[releases](t, c.do("POST", resource(id, "/release"), ""))
	if !slices.Equal(got.IDs, []int64{id, second.Backup.ID}) {
		t.Fatal("wrong release set")
	}
	if backupResponse[backup.Summary](t, c.do("GET", resource(alert.Backup.ID, ""), "")).Released {
		t.Fatal("released suspicious file")
	}
	if r := c.sendBackup("next.txt", "/system identity set name=next"); !r.Backup.Released {
		t.Fatal("vendor not approved")
	}
	if r := c.sendBackup("unsafe.txt", "/system identity set name=unsafe\ntoken?"); r.Backup.Released {
		t.Fatal("released new suspicious file")
	}
	if r := c.do("GET", resource(id, "/text?limit=5001"), ""); r.Code != 422 {
		t.Fatal("limit")
	}
	page := backupResponse[backup.Page](t, c.do("GET", resource(id, "/text?from=4&limit=2"), ""))
	if len(page.Lines) != 2 || len(page.Masks) != 1 || page.Masks[0].Line != 5 || page.From != 4 || page.Suspicions == nil {
		t.Fatal("page")
	}
	diff := backupResponse[backup.Comparison](t, c.do("GET", resource(second.Backup.ID, "/diff"), ""))
	if len(diff.Hunks) != 1 || diff.From.ID != id {
		t.Fatal("diff")
	}
	if r := c.do("GET", resource(second.Backup.ID, fmt.Sprintf("/diff?against=%d", alert.Backup.ID)), ""); r.Code != 422 {
		t.Fatal("mixed device diff")
	}
	unknown := c.sendBackup("radio.txt", "hostname radio")
	if unknown.Backup.Vendor != "" || unknown.Backup.Released {
		t.Fatal("unknown brand")
	}
	backupResponse[releases](t, c.do("POST", resource(unknown.Backup.ID, "/release"), ""))
	next := c.sendBackup("radio.txt", "hostname radio\nchanged")
	if next.Backup.Released {
		t.Fatal("unknown auto-approved")
	}
	if r := c.do("PATCH", resource(next.Backup.ID, ""), `{"vendor":"mikrotik"}`); r.Code != 204 {
		t.Fatal("patch")
	}
	if !backupResponse[backup.Summary](t, c.do("GET", resource(next.Backup.ID, ""), "")).Released {
		t.Fatal("corrected brand not released")
	}
}

func TestBackupDeviceChoice(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	r := c.sendBackup("unknown.txt", "nothing recognizable")
	if r.Outcome != "precisa_escolher" || r.Backup.Device != nil || r.Backup.Candidates == nil || *r.Backup.Hold != "escolher_equipamento" {
		t.Fatal("missing manual choice")
	}
	if c.do("POST", resource(r.Backup.ID, "/release"), "").Code != 422 {
		t.Fatal("released orphan")
	}
	a := backupResponse[backup.UploadResult](t, c.do("POST", resource(r.Backup.ID, "/device"), `{"create":{"name":"alpha","role":"borda"}}`))
	if a.Backup.Device.Role != "borda" || a.Outcome != "novo" {
		t.Fatal("create")
	}
	same := c.sendBackup("no-name.txt", "nothing recognizable")
	d := backupResponse[backup.UploadResult](t, c.do("POST", resource(same.Backup.ID, "/device"), fmt.Sprintf(`{"device_id":%d}`, a.Backup.Device.ID)))
	if d.Outcome != "sem_mudanca" || d.Backup.ID != a.Backup.ID {
		t.Fatal("duplicate orphan")
	}
	if b := c.sendBackup("alpha.txt", "unnamed"); b.Backup.Device.ID != a.Backup.Device.ID {
		t.Fatal("filename match")
	}
	b := c.sendBackup("beta.txt", "sysname beta")
	conflict := c.sendBackup("alpha.txt", "sysname beta")
	if conflict.Outcome != "precisa_escolher" || len(conflict.Backup.Candidates) != 2 {
		t.Fatal("ambiguous match")
	}
	conflict = c.sendBackup("alpha-2026.txt", "sysname alpha-2026")
	if conflict.Outcome != "precisa_escolher" || len(conflict.Backup.Candidates) != 1 {
		t.Fatal("similar match")
	}
	other := backupResponse[backup.UploadResult](t, c.upload("arbitrary.txt", "sysname beta\n# serial number = X1", a.Backup.Device.ID))
	if other.Backup.Device.ID != a.Backup.Device.ID {
		t.Fatal("explicit device")
	}
	if x := c.sendBackup("beta.txt", "sysname beta"); x.Outcome != "precisa_escolher" || len(x.Backup.Candidates) != 2 || b.Backup.Device == nil {
		t.Fatal("duplicate hostname")
	}
}

func TestBackupRules(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	ctx := t.Context()
	old := c.sendBackup("old.txt", "sysname old\n# "+syntheticRule+" senha?\npassword="+plantedPassword)
	base := resource(old.Backup.ID, "")
	page := backupResponse[backup.Page](t, c.do("GET", base+"/text?from=3", ""))
	if len(page.Suspicions) != 0 {
		t.Fatal("out of range span")
	}
	dismissed := backupResponse[backup.Summary](t, c.do("POST", base+"/dismiss", `{"line":2,"start":16,"end":21}`))
	if dismissed.SuspicionCount != 0 {
		t.Fatal("dismiss")
	}
	backupResponse[map[string][]int64](t, c.do("POST", base+"/release", ""))
	next := c.sendBackup("test.txt", "sysname test\n# ação 🦊 custom="+syntheticRule+"\npassword-policy")
	mask := resource(next.Backup.ID, "/mask")
	for _, sel := range []string{`{"line":2,"start":-1,"end":1}`, `{"line":2,"start":16,"end":18}`, `{"line":3,"start":0,"end":8}`} {
		if c.do("POST", mask, sel).Code != 422 {
			t.Error("accepted invalid rule")
		}
	}
	input := fmt.Sprintf(`{"line":2,"start":%d,"end":%d}`, len([]rune("# ação 🦊 custom=")), len([]rune("# ação 🦊 custom="+syntheticRule)))
	result := backupResponse[backup.MaskResult](t, c.do("POST", mask, input))
	if result.Reprocessed != 2 || result.Backup.MaskCount != 1 || !result.Backup.Released {
		t.Fatal("reprocess")
	}
	updated := backupResponse[backup.Page](t, c.do("GET", base+"/text", ""))
	if len(updated.Masks) != 2 || len(updated.Suspicions) != 0 || updated.LineCount != 3 {
		t.Fatal("lost dismissal or mask")
	}
	rules := backupResponse[struct{ Items []store.BackupRulesRow }](t, c.do("GET", "/api/redaction-rules", ""))
	if len(rules.Items) != 1 || rules.Items[0].KeyPrefix != "custom=" || !rules.Items[0].HasLiteral {
		t.Fatal("rule metadata")
	}
	future := c.sendBackup("future.txt", "sysname future\ncustom="+changedRule+"\n# "+syntheticRule)
	if future.Backup.MaskCount != 2 {
		t.Fatal("rule missing on future upload")
	}
	backupResponse[backup.Page](t, c.do("GET", resource(future.Backup.ID, "/text"), ""))
	b := backupResponse[backup.MaskResult](t, c.do("POST", mask, `{"line":3,"start":10,"end":15}`))
	if b.Backup.Released || b.Backup.SuspicionCount != 1 {
		t.Fatal("new warning did not revoke access")
	}
	ids, err := s.Q.BackupIDsForReview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		row, err := s.Q.LoadBackupForReview(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		noSecrets(t, []byte(row.MaskedText))
		noSecrets(t, row.OriginalEncrypted)
		noSecrets(t, row.Masks)
		noSecrets(t, row.Suspicions)
	}
	stored, err := s.Q.EncryptedBackupRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range stored {
		noSecrets(t, rule.LiteralEncrypted)
	}
	audit, err := s.Q.ListAudit(ctx, store.ListAuditParams{Limit: 100})
	if err != nil || len(audit) < 8 {
		t.Fatal("missing audit entries")
	}
	raw, _ := json.Marshal(audit)
	noSecrets(t, raw)
	if c.do("DELETE", fmt.Sprintf("/api/redaction-rules/%d", result.RuleID), "").Code != 204 {
		t.Fatal("delete")
	}
	if after := c.sendBackup("post.txt", "sysname post\ncustom=ordinary"); after.Backup.MaskCount != 0 {
		t.Fatal("retired rule applied")
	}
}

func TestUploadLimits(t *testing.T) {
	s := newTestServer(t)
	s.Cfg.MaxUploadBytes = 32
	c := newClient(t, s)
	for data, code := range map[string]string{"\x00a": "arquivo_binario", "\x88\xac\xa1\xb1": "backup_mikrotik", "": "arquivo_vazio", strings.Repeat("x", 33): "muito_grande"} {
		rec := c.upload("a.txt", data, 0)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), code) {
			t.Errorf("expected %s, got %d", code, rec.Code)
		}
	}
	if c.upload("x.txt", strings.Repeat("x", 32), 0).Code != 200 {
		t.Fatal("multipart overhead counted as file bytes")
	}
}

func TestParallelBackups(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	var group sync.WaitGroup
	for i := range 200 {
		group.Go(func() {
			name := fmt.Sprintf("edge%03d", i)
			content := "sysname " + name + "\npassword=" + plantedPassword
			want := 200
			if i%10 == 0 {
				content = "\x00"
				want = 422
			}
			resp := c.upload(name+".txt", content, 0)
			if resp.Code != want || bytes.Contains(resp.Body.Bytes(), []byte(plantedPassword)) {
				t.Errorf("upload %d: %d", i, resp.Code)
			}
		})
	}
	group.Wait()
	ids, err := s.Q.BackupIDsForReview(t.Context())
	if err != nil || len(ids) != 180 {
		t.Fatal("expected 180 stored versions", len(ids), err)
	}
	for i := range 24 {
		group.Go(func() {
			data := "sysname shared"
			if i >= 12 {
				data += fmt.Sprintf("\n# %d", i)
			}
			if rec := c.upload("shared.txt", data, 0); rec.Code != 200 {
				t.Errorf("concurrent version: %d", rec.Code)
			}
		})
		if i == 11 {
			group.Wait()
		}
	}
	group.Wait()
	items := backupResponse[struct{ Items []backup.Summary }](t, c.do("GET", "/api/backups/pending", ""))
	versions := map[int32]bool{}
	var id int64
	for _, item := range items.Items {
		if item.Hostname != "shared" {
			continue
		}
		if item.Device == nil || id != 0 && id != item.Device.ID {
			t.Fatal("split device")
		}
		id = item.Device.ID
		versions[item.Version] = true
	}
	if len(items.Items) != 193 || len(versions) != 13 || !versions[13] {
		t.Fatal("bad concurrent versions", len(items.Items), len(versions))
	}
}

func TestBackupCiphertextBinding(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	ctx := t.Context()
	a := c.sendBackup("a.txt", "sysname alpha\r\n# "+syntheticRule+"\r\n")
	b := c.sendBackup("b.txt", "sysname beta\r\n# "+syntheticRule+"\r\n")
	left, err := s.Q.LoadBackupForReview(ctx, a.Backup.ID)
	if err != nil {
		t.Fatal(err)
	}
	right, err := s.Q.LoadBackupForReview(ctx, b.Backup.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(left.OriginalEncrypted[:12], right.OriginalEncrypted[:12]) {
		t.Fatal("reused nonce")
	}
	if err := s.Q.SealBackup(ctx, store.SealBackupParams{ID: right.ID, OriginalEncrypted: left.OriginalEncrypted}); err != nil {
		t.Fatal(err)
	}
	res := c.do("POST", resource(left.ID, "/mask"), `{"line":2,"start":2,"end":15}`)
	noSecrets(t, res.Body.Bytes())
	if res.Code != 500 {
		t.Fatal("ciphertext swap accepted")
	}
	rules, err := s.Q.BackupRules(ctx)
	if err != nil || len(rules) != 0 {
		t.Fatal("failed rebuild committed a rule")
	}
	unchanged, err := s.Q.BackupReviewText(ctx, left.ID)
	if err != nil || unchanged.MaskedText != left.MaskedText {
		t.Fatal("partial rebuild committed")
	}
}

func TestManualReleasePreservesQueueOrder(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	older := c.sendBackup("core.txt", "sysname core\ntoken?")
	newer := c.sendBackup("core.txt", "sysname core\n# updated")
	other := c.sendBackup("other.txt", "sysname other\nsenha?")
	if older.Backup.SuspicionCount != 1 || other.Backup.SuspicionCount != 1 || newer.Backup.Released {
		t.Fatal("invalid initial review status")
	}
	resp := backupResponse[struct {
		IDs []int64 `json:"released_ids"`
	}](t, c.do("POST", resource(older.Backup.ID, "/release"), ""))
	if !slices.Equal(resp.IDs, []int64{older.Backup.ID, newer.Backup.ID}) {
		t.Error("wrong release order or scope")
	}
}
