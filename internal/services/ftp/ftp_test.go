package ftp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/textproto"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"mimic/internal/network/store"
	"mimic/internal/network/testdb"
	"mimic/internal/network/unm"
	"mimic/pkg/crypto"
)

// sender is what UNM2000 does: an old and simple FTP client.
type sender struct {
	t *testing.T
	*textproto.Conn
	raw net.Conn
}

func dial(t *testing.T, addr string) *sender {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	return &sender{t, textproto.NewConn(c), c}
}

func (s *sender) do(want int, format string, args ...any) string {
	s.t.Helper()
	if format != "" {
		if err := s.PrintfLine(format, args...); err != nil {
			s.t.Fatal(err)
		}
	}
	code, msg, err := s.ReadResponse(0)
	if err != nil || code != want {
		s.t.Fatalf("%s: %d %s %v, want %d", fmt.Sprintf(format, args...), code, msg, err, want)
	}
	return msg
}

func (s *sender) login(password string) {
	s.t.Helper()
	s.do(220, "")
	s.do(331, "USER unm2000")
	s.do(230, "PASS %s", password)
}

var pasv = regexp.MustCompile(`\((\d+),(\d+),(\d+),(\d+),(\d+),(\d+)\)`)

func (s *sender) passive() net.Conn {
	s.t.Helper()
	m := pasv.FindStringSubmatch(s.do(227, "PASV"))
	if got := strings.Join(m[1:5], "."); got != "127.0.0.1" {
		s.t.Fatalf("told to connect to %s", got)
	}
	hi, _ := strconv.Atoi(m[5])
	lo, _ := strconv.Atoi(m[6])
	c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(hi<<8|lo)))
	if err != nil {
		s.t.Fatal(err)
	}
	return c
}

func (s *sender) send(name string, data []byte) {
	s.t.Helper()
	c := s.passive()
	s.do(150, "STOR %s", name)
	if _, err := c.Write(data); err != nil {
		s.t.Fatal(err)
	}
	_ = c.Close()
	s.do(226, "")
}

func TestReceive(t *testing.T) {
	db := testdb.New(t)
	q := store.New(db)
	dir := filepath.Join(t.TempDir(), "unm")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	s := unm.New(db, bytes.Repeat([]byte{1}, 32), dir, Server{Addr: addr}, slog.New(slog.DiscardHandler))
	hashed, err := crypto.HashPassword("SENHA")
	if err != nil {
		t.Fatal(err)
	}
	set := store.SaveUNMSettingsParams{Enabled: true, Allowed: []string{"192.0.2.10"}, PublicIp: "127.0.0.1", PasswordHash: hashed, KeepDays: 30, MaxGb: 1}
	apply := func() {
		t.Helper()
		if err := q.SaveUNMSettings(t.Context(), set); err != nil {
			t.Fatal(err)
		}
		if err := s.Apply(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	// Off by default.
	if _, err := net.Dial("tcp", addr); err == nil {
		t.Fatal("listening before someone turned it on")
	}
	apply()
	go func() { defer close(done); s.Run(ctx) }()
	defer func() { cancel(); <-done }()

	// Another address does not get a word.
	c := dial(t, addr)
	if b, _ := io.ReadAll(c.raw); len(b) != 0 {
		t.Fatalf("answered a stranger: %q", b)
	}
	if r := s.State().Refused; r == nil || r.What != "127.0.0.1" || r.Why != "endereco" {
		t.Fatalf("%+v", r)
	}
	set.Allowed = []string{"127.0.0.1"}
	apply()

	c = dial(t, addr)
	c.do(220, "")
	c.do(331, "USER unm2000")
	c.do(530, "PASS errada")

	c = dial(t, addr)
	c.login("SENHA")
	content := append(bytes.Repeat([]byte("onu 1\r\n"), 30_000), 0, 0xff) // with line ends that text mode would change
	c.do(200, "TYPE A")
	c.do(250, "CWD /backup/OLT-1")
	c.do(257, "MKD 2027-01-02")
	c.send("olt1.tmp", content)
	if size := c.do(213, "SIZE olt1.tmp"); size != strconv.Itoa(len(content)) {
		t.Errorf("size %s", size)
	}
	c.do(350, "RNFR olt1.tmp")
	c.do(250, "RNTO olt1.zip")
	c.send("igual.zip", content)
	c.send("vazio.zip", nil)

	files, err := q.ListUNMFiles(t.Context(), 10)
	if err != nil || len(files) != 3 || files[2].Path != "backup/OLT-1/olt1.zip" || files[2].Size != int64(len(content)) || files[2].Repeated || !files[1].Repeated || files[0].Kind != "empty" {
		t.Fatalf("%+v %v", files, err)
	}
	_, r, err := s.Open(t.Context(), files[2].ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	_ = r.Close()
	if !bytes.Equal(got, content) {
		t.Fatal("the file changed on the way")
	}
	blobs := func(want int) {
		t.Helper()
		list, _ := filepath.Glob(filepath.Join(dir, "*"))
		if len(list) != want {
			t.Fatalf("%d files on the disk, want %d: %v", len(list), want, list)
		}
		for _, f := range list {
			if b, _ := os.ReadFile(f); bytes.Contains(b, []byte("onu 1")) { //nolint:gosec // test folder
				t.Fatal("stored in the clear")
			}
		}
	}
	blobs(2)

	// It only receives. Another connection does not even see what is stored.
	c = dial(t, addr)
	c.login("SENHA")
	c.do(550, "DELE /backup/OLT-1/olt1.zip")
	c.do(550, "RNFR /backup/OLT-1/olt1.zip")
	c.do(550, "SIZE /backup/OLT-1/olt1.zip")
	data := c.passive()
	c.do(550, "RETR /backup/OLT-1/olt1.zip")
	_ = data.Close()
	data = c.passive()
	c.do(150, "LIST /backup/OLT-1")
	if b, _ := io.ReadAll(data); len(b) != 0 {
		t.Errorf("listed %q", b)
	}
	c.do(226, "")
	c.passive()
	c.do(550, "APPE /backup/OLT-1/olt1.zip")
	c.do(350, "REST 10")
	c.do(550, "STOR /backup/OLT-1/olt1.zip")

	// A file that stops in the middle is not kept. Turning the server off drops who is sending.
	data = c.passive()
	c.do(150, "STOR cortado.zip")
	_, _ = data.Write(content)
	set.Enabled = false
	apply()
	_ = data.(*net.TCPConn).SetLinger(0)
	_ = data.Close()
	for end := time.Now().Add(5 * time.Second); s.State().Broken == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("nobody noticed the broken file")
		}
	}
	if b := s.State().Broken; b.What != "cortado.zip" || b.Why != "interrompido" {
		t.Errorf("%+v", b)
	}
	blobs(2)
	if _, err := net.Dial("tcp", addr); err == nil {
		t.Error("still listening")
	}

	// Equal files share the disk until the last one goes.
	if _, err := s.Delete(t.Context(), files[2].ID); err != nil {
		t.Fatal(err)
	}
	blobs(2)
	if _, err := db.Exec(t.Context(), `UPDATE unm_files SET received_at = now() - interval '40 days' WHERE id = $1`, files[1].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Clean(t.Context()); err != nil {
		t.Fatal(err)
	}
	blobs(1)
	// Nothing new arrives, so the last one stays, however old.
	if _, err := db.Exec(t.Context(), `UPDATE unm_files SET received_at = now() - interval '900 days'`); err != nil {
		t.Fatal(err)
	}
	if err := s.Clean(t.Context()); err != nil {
		t.Fatal(err)
	}
	blobs(1)
}

func TestLimit(t *testing.T) {
	db := testdb.New(t)
	if _, err := db.Exec(t.Context(), `INSERT INTO unm_files(path,size,sha256,blob,kind,from_ip) VALUES ('a', (1::bigint<<30) - 10, 'x', 'x', 'zip', '192.0.2.1'); UPDATE unm_settings SET max_gb = 1`); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s := unm.New(db, bytes.Repeat([]byte{1}, 32), dir, nil, slog.New(slog.DiscardHandler))
	if err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	u, err := s.Receive(address(&net.TCPAddr{IP: net.IPv4(192, 0, 2, 1)}), "/b")
	if err != nil {
		t.Fatal(err)
	}
	_, err = u.Write(make([]byte, 11))
	if err == nil {
		t.Error("went over the limit")
	}
	_, _, _ = u.Finish(err)
	if list, _ := os.ReadDir(dir); len(list) != 0 || s.State().Broken.Why != "limite" {
		t.Errorf("%v %+v", list, s.State().Broken)
	}
}
