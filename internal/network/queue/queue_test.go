package queue

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/store"
	"mimic/internal/network/testdb"
)

func TestLargeMapping(t *testing.T) {
	old := make([]string, 50000)
	for i := range old {
		old[i] = fmt.Sprint(i)
	}
	current := append([]string{"insert"}, old...)
	current[300] = "changed"
	m := lineMap(old, current)
	if m[1] != 2 || m[300] != 0 || m[50000] != 50001 {
		t.Fatal("incorrect mapping")
	}
}

func TestOrderAndPartialCarry(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	q := store.New(db)
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO public.users(username) VALUES ('test');
 INSERT INTO mcp_tokens(name,token_hash,scope,created_by) VALUES ('test','-','read_write',1);
 INSERT INTO devices(name,role) VALUES ('A','core'),('B','borda'),('C','outro'),('D','acesso'),('E','switch'),('F','cpe');
 INSERT INTO paths(name,kind,position) VALUES ('backup','reserva',1),('main2','principal',2),('main1','principal',1);
 INSERT INTO path_hops(path_id,position,device_id) VALUES (1,1,3),(2,1,4),(3,2,5),(3,1,6);
 INSERT INTO backups(device_id,uploaded_by,filename,sha256,original_encrypted,masked_text,line_count,mcp_liberado)
 SELECT id,1,'test','-','-',E'first\nsecond\nlast',3,true FROM devices ORDER BY id`)
	enqueue := func(id int64) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return Enqueue(ctx, store.New(tx), id) }); err != nil {
			t.Fatal(err)
		}
	}
	for id := int64(1); id <= 6; id++ {
		enqueue(id)
	}
	rows, err := q.QueueList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var order strings.Builder
	for _, row := range rows {
		order.WriteString(row.Name)
	}
	if order.String() != "FEDCAB" {
		t.Fatal(order.String())
	}
	if _, err := q.QueueBoost(ctx, 1); err != nil {
		t.Fatal(err)
	}
	r, err := Next(ctx, q, 1)
	if err != nil || r.BackupID != 1 {
		t.Fatal(r, err)
	}
	if err := Deliver(ctx, q, 1, r, 1, 2); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO inventory_items(backup_id,kind,name,line_start,line_end)
 VALUES (1,'interface','first',1,1),(1,'interface','second',2,2);
 INSERT INTO backups(device_id,version,uploaded_by,filename,sha256,original_encrypted,masked_text,line_count,mcp_liberado)
 VALUES (1,2,1,'test','-','-',E'new\nfirst\nchanged\nlast',4,true)`)
	enqueue(7)
	enqueue(7)
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM inventory_items WHERE backup_id=7 AND line_start=2 AND line_end=2 AND name='first'`).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	rows, err = q.QueueList(ctx)
	if err != nil || len(rows) != 6 {
		t.Fatal(err, len(rows))
	}
	percent, missing := Coverage(4, rows[4].Delivered)
	if percent != 25 || fmt.Sprint(missing) != "[{1 1} {3 4}]" {
		t.Fatal(percent, missing)
	}
}

func TestLineMapFromZeroContextEdits(t *testing.T) {
	previous := diff
	t.Cleanup(func() { SetDiff(previous) })
	SetDiff(func(_, _ []string) ([]int, []int) { return []int{2, 4}, []int{1, 3} })
	got := lineMap([]string{"a", "b", "c", "d", "e"}, []string{"header", "a", "changed", "c", "e"})
	if fmt.Sprint(got) != "[0 2 0 4 0 5]" {
		t.Fatal(got)
	}
}
