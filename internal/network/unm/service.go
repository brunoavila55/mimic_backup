// Package unm keeps the backups that UNM2000, the manager of FiberHome OLTs, sends by FTP. What arrives
// is stored encrypted and is not shown to any AI: nobody confirmed yet what these files have inside.
package unm

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/store"
	"mimic/pkg/crypto"
)

// User is the only name that enters. What protects the door is the address and the password.
const User = "unm2000"

// FTP is the server that speaks the protocol and gives each file to the service.
type FTP interface {
	// Serve starts to listen. stop also drops who is connected.
	Serve(s *Service, publicIP string) (stop func(), err error)
}

// Service receives, lists and deletes the files.
type Service struct {
	q    *store.Queries
	db   *pgxpool.Pool
	key  []byte
	dir  string
	ftp  FTP
	log  *slog.Logger
	wake chan struct{}

	applying sync.Mutex // one change of the server at a time
	stop     func()

	files sync.Mutex // equal files share a blob, so storing and deleting take turns

	mu      sync.Mutex
	set     store.GetUNMSettingsRow
	writing int64 // bytes of files that are still arriving
	state   State
}

// State is what happened since Mimic started.
type State struct {
	Listening bool   `json:"listening"`
	Problem   string `json:"problem"`
	Refused   *Event `json:"refused"` // who was sent away
	Broken    *Event `json:"broken"`  // the last file that did not arrive whole
}

// Event is something that a person may need to solve.
type Event struct {
	At   time.Time `json:"at"`
	What string    `json:"what"`
	Why  string    `json:"why"`
}

// New prepares the service. Nothing listens before Run.
func New(db *pgxpool.Pool, key []byte, dir string, ftp FTP, log *slog.Logger) *Service {
	return &Service{db: db, q: store.New(db), key: key, dir: dir, ftp: ftp, log: log, wake: make(chan struct{}, 1)}
}

// Run keeps the server as the settings say, and deletes what is too old, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	if parts, err := filepath.Glob(filepath.Join(s.dir, "*.part")); err == nil { // left by a sudden stop
		for _, p := range parts {
			_ = os.Remove(p)
		}
	}
	if err := s.Apply(ctx); err != nil && ctx.Err() == nil {
		s.log.Error("unm: start", "error", err)
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := s.Clean(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("unm: delete old files", "error", err)
		}
		select {
		case <-ctx.Done():
			s.applying.Lock()
			defer s.applying.Unlock()
			s.close()
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

func (s *Service) close() {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

// Apply reads the settings and starts the server again. A server that does not start is a problem for
// the screen and not an error.
func (s *Service) Apply(ctx context.Context) error {
	s.applying.Lock()
	defer s.applying.Unlock()
	set, err := s.q.GetUNMSettings(ctx)
	if err != nil {
		return err
	}
	s.close()
	s.mu.Lock()
	s.set, s.state.Listening, s.state.Problem = set, false, ""
	s.mu.Unlock()
	if !set.Enabled {
		return nil
	}
	problem := ""
	if err := s.writable(); err != nil {
		s.log.Error("unm: folder", "error", err)
		problem = "O Mimic não consegue gravar na pasta dos arquivos. Confira o volume de dados."
	} else if s.stop, err = s.ftp.Serve(s, set.PublicIp); err != nil {
		s.log.Error("unm: listen", "error", err)
		problem = "A porta do FTP está ocupada ou bloqueada no servidor do Mimic."
	}
	s.mu.Lock()
	s.state.Listening, s.state.Problem = problem == "", problem
	s.mu.Unlock()
	return nil
}

func (s *Service) writable() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, "test*.part")
	if err != nil {
		return err
	}
	_ = f.Close()
	return os.Remove(f.Name())
}

// State tells how the server is.
func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *Service) refuse(from netip.Addr, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Refused = &Event{time.Now(), from.String(), why}
}

// Allowed says if an address may connect.
func (s *Service) Allowed(from netip.Addr) bool {
	from = from.Unmap()
	s.mu.Lock()
	ok := s.set.Enabled && slices.Contains(s.set.Allowed, from.String())
	s.mu.Unlock()
	if !ok {
		s.refuse(from, "endereco")
	}
	return ok
}

// Login checks who already came from an allowed address.
func (s *Service) Login(from netip.Addr, user, password string) bool {
	s.mu.Lock()
	hash := s.set.PasswordHash
	s.mu.Unlock()
	if user == User && hash != "" && crypto.CheckPasswordHash(password, hash) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r := s.state.Refused; r != nil && r.What == from.Unmap().String() {
			s.state.Refused = nil // solved
		}
		return true
	}
	s.refuse(from.Unmap(), "senha")
	return false
}

// Upload is a file that is arriving.
type Upload struct {
	s     *Service
	path  string
	from  netip.Addr
	tmp   *os.File
	out   *sealer
	hash  hash.Hash
	head  []byte
	size  int64
	limit int64
}

var errFull = errors.New("no space left for these files")

// Receive starts to store a file. Call Finish at the end, whatever happens.
func (s *Service) Receive(from netip.Addr, path string) (*Upload, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	total, err := s.q.UNMTotals(ctx)
	if err != nil {
		return nil, err
	}
	u := &Upload{s: s, path: tidy(path), from: from.Unmap(), hash: sha256.New()}
	s.mu.Lock()
	u.limit = int64(s.set.MaxGb)<<30 - total.Bytes
	s.mu.Unlock()
	if u.limit <= 0 {
		u.broken(errFull)
		return nil, errFull
	}
	if u.tmp, err = os.CreateTemp(s.dir, "*.part"); err != nil {
		u.broken(err)
		return nil, err
	}
	if u.out, err = seal(u.tmp, s.key); err != nil {
		u.discard()
		u.broken(err)
		return nil, err
	}
	return u, nil
}

// tidy keeps a name that can be shown and stored. Systems in Chinese send bytes that are not UTF-8.
func tidy(path string) string {
	path = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(strings.TrimLeft(path, "/"), "_"))
	if r := []rune(path); len(r) > 400 {
		path = "…" + string(r[len(r)-400:])
	}
	if path == "" {
		return "_"
	}
	return path
}

func (u *Upload) Write(p []byte) (int, error) {
	u.s.mu.Lock()
	u.s.writing += int64(len(p))
	full := u.s.writing > u.limit
	u.s.mu.Unlock()
	u.size += int64(len(p))
	if full {
		return 0, errFull
	}
	if room := 512 - len(u.head); room > 0 {
		u.head = append(u.head, p[:min(room, len(p))]...)
	}
	u.hash.Write(p)
	return u.out.Write(p)
}

func (u *Upload) discard() {
	_ = u.tmp.Close()
	_ = os.Remove(u.tmp.Name())
}

func (u *Upload) broken(err error) {
	why := "interrompido"
	switch {
	case errors.Is(err, errFull):
		why = "limite"
	case errors.As(err, new(*fs.PathError)):
		why = "disco"
	}
	u.s.log.Warn("unm: file not stored", "reason", why, "error", err)
	u.s.mu.Lock()
	defer u.s.mu.Unlock()
	u.s.state.Broken = &Event{time.Now(), u.path, why}
}

// Finish stores the file, or throws it away when failed is not nil.
func (u *Upload) Finish(failed error) (id, size int64, err error) {
	defer func() {
		u.s.mu.Lock()
		u.s.writing -= u.size
		u.s.mu.Unlock()
		if err != nil {
			u.discard()
			u.broken(err)
		}
	}()
	if failed != nil {
		return 0, 0, failed
	}
	if err := errors.Join(u.out.Close(), u.tmp.Sync(), u.tmp.Close()); err != nil {
		return 0, 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sum := u.hash.Sum(nil)
	u.s.files.Lock()
	defer u.s.files.Unlock()
	blob, err := u.s.q.EqualUNMFile(ctx, sum)
	isNew := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !isNew {
		return 0, 0, err
	}
	if !isNew {
		if _, err := os.Stat(filepath.Join(u.s.dir, blob)); err != nil { // it was lost, and this one replaces it
			isNew = true
		}
	} else {
		blob = strings.ToLower(rand.Text())
	}
	target := filepath.Join(u.s.dir, blob)
	if isNew {
		err = os.Rename(u.tmp.Name(), target)
	} else {
		err = os.Remove(u.tmp.Name())
	}
	if err != nil {
		return 0, 0, err
	}
	id, err = u.s.q.InsertUNMFile(ctx, store.InsertUNMFileParams{Path: u.path, Size: u.size, Sha256: sum, Blob: blob, Kind: kind(u.head), FromIp: u.from.String()})
	if err != nil {
		u.s.forget(ctx, blob)
		return 0, 0, err
	}
	u.s.mu.Lock()
	if b := u.s.state.Broken; b != nil && b.What == u.path {
		u.s.state.Broken = nil // it came again, whole
	}
	u.s.mu.Unlock()
	select { // the new file may make others too old
	case u.s.wake <- struct{}{}:
	default:
	}
	return id, u.size, nil
}

// Rename gives another name to a file, because some senders use a temporary one until the end.
func (s *Service) Rename(id int64, path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	n, err := s.q.RenameUNMFile(ctx, store.RenameUNMFileParams{ID: id, Path: tidy(path)})
	if err == nil && n == 0 {
		err = fs.ErrNotExist
	}
	return err
}

// kind recognizes a file by its first bytes. The name could say anything.
func kind(head []byte) string {
	for _, k := range [][2]string{{"\x1f\x8b", "gzip"}, {"PK\x03\x04", "zip"}, {"7z\xbc\xaf\x27\x1c", "7z"}, {"Rar!\x1a\x07", "rar"}, {"<?xml", "xml"}, {"\xef\xbb\xbf<?xml", "xml"}} {
		if bytes.HasPrefix(head, []byte(k[0])) {
			return k[1]
		}
	}
	if len(head) == 0 {
		return "empty"
	}
	if len(head) > 262 && string(head[257:262]) == "ustar" {
		return "tar"
	}
	for len(head) > 0 {
		r, n := utf8.DecodeRune(head)
		if r == utf8.RuneError && n == 1 && utf8.FullRune(head) || unicode.IsControl(r) && !unicode.IsSpace(r) {
			return "binary"
		}
		head = head[n:]
	}
	return "text"
}

// Open reads a stored file as it arrived.
func (s *Service) Open(ctx context.Context, id int64) (store.UnmFile, io.ReadCloser, error) {
	f, err := s.q.GetUNMFile(ctx, id)
	if err != nil {
		return f, nil, err
	}
	file, err := os.Open(filepath.Join(s.dir, f.Blob)) //nolint:gosec // the name was made by Finish
	if err != nil {
		return f, nil, err
	}
	// Reads it all once before, because an answer that started cannot say anymore that the file is damaged.
	r, err := unseal(file, s.key)
	if err == nil {
		_, err = io.Copy(io.Discard, r)
	}
	if err == nil {
		_, err = file.Seek(0, io.SeekStart)
	}
	if err == nil {
		r, err = unseal(file, s.key)
	}
	if err != nil {
		_ = file.Close()
		return f, nil, err
	}
	return f, struct {
		io.Reader
		io.Closer
	}{r, file}, nil
}

// Delete removes a file and returns its name.
func (s *Service) Delete(ctx context.Context, id int64) (string, error) {
	s.files.Lock()
	defer s.files.Unlock()
	f, err := s.q.DeleteUNMFile(ctx, id)
	if err == nil {
		s.forget(ctx, f.Blob)
	}
	return f.Path, err
}

// Clean deletes what is older than the settings say.
func (s *Service) Clean(ctx context.Context) error {
	s.files.Lock()
	defer s.files.Unlock()
	blobs, err := s.q.DeleteOldUNMFiles(ctx)
	if err != nil {
		return err
	}
	slices.Sort(blobs)
	for _, b := range slices.Compact(blobs) {
		s.forget(ctx, b)
	}
	return nil
}

// forget removes from the disk what no file uses anymore.
func (s *Service) forget(ctx context.Context, blob string) {
	used, err := s.q.UNMBlobUsed(ctx, blob)
	if err == nil && !used {
		err = os.Remove(filepath.Join(s.dir, blob))
	}
	if err != nil {
		s.log.Error("unm: delete from the disk", "error", fmt.Sprint(err))
	}
}
