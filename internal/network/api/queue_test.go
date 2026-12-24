package httpapi

import (
	"encoding/json"
	"testing"
)

func TestQueueRoutes(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	empty := c.do("GET", "/api/queue", "")
	if empty.Code != 200 {
		t.Fatal("queue unavailable")
	}
	var list struct {
		Counts map[string]int `json:"counts"`
		Items  []struct {
			ID       int64   `json:"id"`
			Coverage int     `json:"coverage"`
			Position int     `json:"position"`
			PathName *string `json:"path_name"`
			Boosted  bool    `json:"boosted"`
		} `json:"items"`
	}
	if err := json.Unmarshal(empty.Body.Bytes(), &list); err != nil || list.Items == nil || len(list.Counts) != 4 {
		t.Fatal("empty response", err)
	}
	_, err := s.DB.Exec(t.Context(), `INSERT INTO devices(name) VALUES ('A'),('B'),('C');
 INSERT INTO backups(device_id,filename,uploaded_by,sha256,original_encrypted,masked_text,line_count,mcp_liberado)
 SELECT id,'test',1,'-','-',E'one\ntwo',2,id<>3 FROM devices ORDER BY id;
 INSERT INTO reading_queue(backup_id,delivered) VALUES (1,'{}'),(2,'{[1,2)}'),(3,'{}')`)
	if err != nil {
		t.Fatal(err)
	}
	if rec := c.do("POST", "/api/queue/2/boost", ""); rec.Code != 204 {
		t.Fatal("boost", rec.Code)
	}
	rec := c.do("GET", "/api/queue", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 2 || list.Counts["pendente"] != 2 {
		t.Fatal("queue", err)
	}
	row := list.Items[0]
	if row.ID != 2 || !row.Boosted || row.Position != 1 || row.PathName != nil || row.Coverage != 50 {
		t.Fatal("incorrect queue detail")
	}
	c.user.Role = "Viewer"
	if rec := c.do("POST", "/api/queue/1/boost", ""); rec.Code != 403 {
		t.Fatal("a viewer changed the queue")
	}
}
