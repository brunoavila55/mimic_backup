package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestCasesAreShownAndClosedByAPerson(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	user := firstUserID(t, s)
	id := func(sql string, args ...any) (n int64) {
		t.Helper()
		if err := s.DB.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	device := id(`INSERT INTO devices(name,role) VALUES ('core-a','core') RETURNING id`)
	backup := func(version int, text string) int64 {
		return id(`INSERT INTO backups(device_id,version,filename,sha256,original_encrypted,masked_text,line_count,mcp_liberado)
 VALUES ($1,$2,'x','\x01','\x02',$3,$4,true) RETURNING id`, device, version, text, strings.Count(text, "\n")+1)
	}
	old, current := backup(1, "a\nout=ether1"), backup(2, "a\nout=ether2")
	token := id(`INSERT INTO mcp_tokens(name,token_hash,scope,created_by) VALUES ('t','\x01','read_write',$1) RETURNING id`, user)
	kase := id(`INSERT INTO cases(problem,token_id) VALUES ('sem internet',$1) RETURNING id`, token)
	id(`INSERT INTO case_devices(case_id,device_id) VALUES ($1,$2) RETURNING case_id`, kase, device)
	id(`INSERT INTO case_checks(case_id,device_id,kind) VALUES ($1,$2,'log') RETURNING id`, kase, device)
	id(`INSERT INTO case_evidences(case_id,backup_id,base_backup_id) VALUES ($1,$2,$3) RETURNING id`, kase, current, old)
	id(`INSERT INTO case_evidences(case_id,backup_id,line_start,line_end) VALUES ($1,$2,2,2) RETURNING id`, kase, current)

	do := func(method, path string, body any, status int, out any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		rec := c.do(method, "/api"+path, string(raw))
		if rec.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	path := fmt.Sprintf("/cases/%d", kase)
	var list struct{ Items []caseJSON }
	do("GET", fmt.Sprintf("/cases?device_id=%d", device), nil, 200, &list)
	if len(list.Items) != 1 || !list.Items[0].Active || list.Items[0].Provider != "code" || list.Items[0].Devices[0].Name != "core-a" {
		t.Fatalf("%+v", list)
	}
	var d caseDetailJSON
	do("GET", path, nil, 200, &d)
	if len(d.Evidences) != 2 || len(d.Evidences[0].Changes) != 2 || d.Evidences[0].Changes[1].Text != "out=ether2" || d.Evidences[1].Excerpt == nil || len(d.Checks) != 1 {
		t.Fatalf("%+v", d)
	}
	for _, body := range []map[string]any{{"status": "aguardando"}, {"status": "descartado"}, {"status": "resolvido", "note": strings.Repeat("x", 301)}} {
		do("POST", path+"/status", body, 422, nil)
	}
	do("POST", path+"/status", map[string]any{"status": "descartado", "note": "era o cabo"}, 200, &d)
	if d.Status != "descartado" || d.StatusNote != "era o cabo" || d.StatusByName == nil || d.Active {
		t.Fatalf("%+v", d)
	}
	do("POST", path+"/status", map[string]any{"status": "aberto"}, 200, &d)
	if d.Status != "investigando" || d.StatusNote != "" {
		t.Fatalf("%+v", d)
	}
	do("GET", "/cases/999", nil, 404, nil)
}
