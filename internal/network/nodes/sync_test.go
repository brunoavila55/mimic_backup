package nodes

import (
	"log/slog"
	"strings"
	"testing"

	"mimic/internal/network/backup"
	"mimic/internal/network/testdb"
	"mimic/pkg/crypto"
)

const secret = "S3nh4-Sintetica-9912"

func config(extra string) string {
	return "/interface bridge\nadd name=lan\n/ppp secret\nadd name=cliente1 password=" + secret + " profile=default\n/system identity\nset name=OUTRO-NOME\n" + extra
}

func TestSyncBringsNodesAndBackups(t *testing.T) {
	db := testdb.New(t)
	s := New(db, backup.New(db, make([]byte, 32), []byte(strings.Repeat("k", 32)), 1<<20), slog.New(slog.DiscardHandler))
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	once := func() {
		t.Helper()
		if err := s.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	text := func(sql string) (v string) {
		t.Helper()
		if err := db.QueryRow(t.Context(), sql).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return
	}
	expect := func(what, sql, want string) {
		t.Helper()
		if got := text(sql); got != want {
			t.Errorf("%s: got %q, want %q", what, got, want)
		}
	}

	// One device was drawn by hand before the node existed, another never gets a node.
	exec(`INSERT INTO devices(name, role) VALUES ('Borda-01', 'borda'), ('Operadora', 'outro')`)
	exec(`INSERT INTO public.nodes(name, vendor, "group", device_model, os_version, serial) VALUES
	 ('core-01', 'mikrotik', 'POP Centro', 'CCR2004', '7.15.3', 'HFX1'), ('BORDA-01', 'mikrotik', 'General', NULL, NULL, NULL), ('core-01', 'cisco', NULL, NULL, NULL, NULL)`)
	exec(`INSERT INTO public.node_backups(node_id, config, status) VALUES (1, $1, 'success'), (1, $2, 'success'), (1, '', 'error')`, config("# velha"), config(""))
	once()
	once() // nothing new: must not duplicate

	expect("devices", `SELECT count(*)::text FROM devices`, "4")
	expect("adopted by name, keeps role", `SELECT role||' '||node_id FROM devices WHERE name='Borda-01'`, "borda 2")
	expect("manual device stays", `SELECT (node_id IS NULL)::text FROM devices WHERE name='Operadora'`, "true")
	expect("new device", `SELECT d.role||' '||d.model||' '||d.os_version||' '||d.serial||' '||s.name FROM devices d JOIN sites s ON s.id=d.site_id WHERE node_id=1`, "core CCR2004 7.15.3 HFX1 POP Centro")
	expect("repeated name", `SELECT name FROM devices WHERE node_id=3`, "core-01 (node 3)")
	expect("default group is not a place", `SELECT count(*)::text FROM sites`, "1")
	expect("only the newest backup", `SELECT count(*)||' '||max(vendor)||' '||bool_or(mcp_liberado)||' '||coalesce(max(uploaded_by)::text,'auto') FROM backups`, "1 mikrotik false auto")
	if m := text(`SELECT masked_text FROM backups`); strings.Contains(m, secret) || !strings.Contains(m, "[SEGREDO:") {
		t.Errorf("secret not masked: %s", m)
	}

	// The next collection becomes a new version, released because the brand was approved.
	exec(`WITH u AS (INSERT INTO public.users(username) VALUES ('ana') RETURNING id) INSERT INTO vendor_approvals(vendor, approved_by) SELECT 'mikrotik', id FROM u`)
	exec(`INSERT INTO public.node_backups(node_id, config, status) VALUES (1, $1, 'success')`, config("/ip dns\nset servers=192.0.2.1\n"))
	exec(`UPDATE public.nodes SET name='core-centro' WHERE id=1`)
	once()
	expect("second version", `SELECT count(*)||' '||max(version)||' '||(array_agg(mcp_liberado ORDER BY version DESC))[1] FROM backups`, "2 2 true")
	expect("queued for reading", `SELECT count(*)::text FROM reading_queue`, "1")
	expect("rename follows", `SELECT name FROM devices WHERE node_id=1`, "core-centro")

	exec(`UPDATE devices SET name='Core do Centro' WHERE node_id=1`)
	exec(`UPDATE public.nodes SET deleted_at=now() WHERE id=1`)
	once()
	expect("deleted node leaves the device and its history", `SELECT (node_id IS NULL)||' '||(SELECT count(*) FROM backups b WHERE b.device_id=d.id) FROM devices d WHERE name='Core do Centro'`, "true 2")

	// Mimic stores the configuration encrypted.
	t.Setenv("SECRET_KEY", strings.Repeat("t", 32))
	sealed, err := crypto.SealText(config("/ip dns\nset servers=192.0.2.9\n"))
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO public.nodes(name, vendor) VALUES ('cifrado', 'mikrotik')`)
	exec(`INSERT INTO public.node_backups(node_id, config, status) SELECT max(id), $1, 'success' FROM public.nodes`, sealed)
	once()
	expect("encrypted backup is read", `SELECT (b.masked_text LIKE '%192.0.2.9%')::text FROM backups b JOIN devices d ON d.id=b.device_id WHERE d.name='cifrado'`, "true")

	// A file that cannot be read is skipped once, not forever.
	exec(`INSERT INTO public.node_backups(node_id, config, status) VALUES (2, $1, 'success')`, strings.Repeat("x\n", 1<<20))
	once()
	expect("bad file skipped", `SELECT node_backup_id::text FROM devices WHERE node_id=2`, "6")
}

func TestRemaskReplacesOldMasks(t *testing.T) {
	db := testdb.New(t)
	b := backup.New(db, make([]byte, 32), []byte(strings.Repeat("k", 32)), 1<<20)
	s := New(db, b, slog.New(slog.DiscardHandler))
	if _, err := db.Exec(t.Context(), `INSERT INTO public.nodes(name, vendor) VALUES ('core-01', 'mikrotik')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO public.node_backups(node_id, config, status) VALUES (1, $1, 'success')`, config("")); err != nil {
		t.Fatal(err)
	}
	if err := s.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	var before, after string
	read := func(v *string) {
		t.Helper()
		if err := db.QueryRow(t.Context(), `SELECT masked_text FROM backups`).Scan(v); err != nil {
			t.Fatal(err)
		}
	}
	read(&before)
	// As if an older Mimic had left part of the password visible.
	if _, err := db.Exec(t.Context(), `UPDATE backups SET masked_text = masked_text || $1`, secret); err != nil {
		t.Fatal(err)
	}
	if n, err := b.Remask(t.Context()); err != nil || n != 1 {
		t.Fatalf("changed=%d err=%v", n, err)
	}
	if read(&after); after != before {
		t.Fatalf("got %q, want %q", after, before)
	}
	if n, err := b.Remask(t.Context()); err != nil || n != 0 {
		t.Fatalf("second run: changed=%d err=%v", n, err)
	}
}

func TestSyncKeepsChoiceAboutAI(t *testing.T) {
	db := testdb.New(t)
	s := New(db, backup.New(db, make([]byte, 32), []byte(strings.Repeat("k", 32)), 1<<20), slog.New(slog.DiscardHandler))
	// The second one was already on the map, shown to the AI and with a released file.
	if _, err := db.Exec(t.Context(), `WITH u AS (INSERT INTO public.users(username) VALUES ('ana') RETURNING id)
	 INSERT INTO vendor_approvals(vendor, approved_by) SELECT 'mikrotik', id FROM u`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO devices(name) VALUES ('cliente-2');
	 INSERT INTO backups(device_id,filename,sha256,original_encrypted,masked_text,line_count,mcp_liberado) VALUES (1,'x','-','-','x',1,true);
	 INSERT INTO reading_queue(backup_id) VALUES (1);
	 INSERT INTO public.nodes(name, vendor, ai_visible) VALUES ('cliente-1','mikrotik',false), ('cliente-2','mikrotik',false), ('core','mikrotik',true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO public.node_backups(node_id, config, status) SELECT id, $1, 'success' FROM public.nodes`, config("")); err != nil {
		t.Fatal(err)
	}
	if err := s.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := db.QueryRow(t.Context(), `SELECT string_agg(d.name||' '||d.ai_visible||' '||(SELECT count(*)||' '||bool_or(b.mcp_liberado) FROM backups b WHERE b.device_id=d.id), ', ' ORDER BY d.name)
	 ||'; queue '||(SELECT count(*) FROM reading_queue) FROM devices d`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "cliente-1 false 1 false, cliente-2 false 2 false, core true 1 true; queue 1"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
