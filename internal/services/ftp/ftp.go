// Package ftp is the FTP server that receives the backups of UNM2000. Who enters can only send: nothing
// stored can be listed, read or deleted from here.
package ftp

import (
	"cmp"
	"crypto/tls"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"

	"mimic/internal/network/unm"
)

// Listen is where the server waits when FTP_ADDR is empty. Ports below 1024 ask for administrator rights.
const Listen = ":2121"

// Passive are the ports for the files in passive mode, the same that docker-compose.ftp.yml opens.
var Passive = ftpserver.PortRange{Start: 30000, End: 30009}

const mostClients = 20

// Server opens the door that the service describes.
type Server struct{ Addr string }

// Serve implements unm.FTP.
func (v Server) Serve(s *unm.Service, publicIP string) (func(), error) {
	l, err := net.Listen("tcp", cmp.Or(v.Addr, Listen))
	if err != nil {
		return nil, err
	}
	d := &driver{s: s, publicIP: publicIP, listener: door{l, s}, clients: map[uint32]ftpserver.ClientContext{}}
	server := ftpserver.NewFtpServer(d)
	if err := server.Listen(); err != nil {
		_ = l.Close()
		return nil, err
	}
	done := make(chan struct{})
	go func() { defer close(done); _ = server.Serve() }()
	return func() {
		_ = server.Stop()
		<-done
		d.dropAll()
	}, nil
}

// door closes at once who is not on the list, before a single word.
type door struct {
	net.Listener
	s *unm.Service
}

func (d door) Accept() (net.Conn, error) {
	for {
		c, err := d.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if d.s.Allowed(address(c.RemoteAddr())) {
			return c, nil
		}
		_ = c.Close()
	}
}

func address(a net.Addr) netip.Addr {
	p, _ := netip.ParseAddrPort(a.String())
	return p.Addr()
}

type driver struct {
	s        *unm.Service
	publicIP string
	listener net.Listener

	mu      sync.Mutex
	closed  bool
	clients map[uint32]ftpserver.ClientContext
}

// What the sender reads says nothing about the server.
var (
	errNotAllowed = errors.New("not allowed")
	errNotStored  = errors.New("the file was not stored")
)

func (d *driver) GetSettings() (*ftpserver.Settings, error) {
	return &ftpserver.Settings{
		Listener: d.listener, PublicHost: d.publicIP, Banner: "Mimic", PassiveTransferPortRange: Passive,
		IdleTimeout: 300, ConnectionTimeout: 30, ActiveTransferPortNon20: true,
		DisableASCIIConversion: true, // a backup is stored as it came, also when the sender says that it is text
		DisableSite:            true, DisableSTAT: true, DisableSYST: false,
	}, nil
}

func (d *driver) ClientConnected(c ftpserver.ClientContext) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || len(d.clients) >= mostClients {
		return "Busy", errNotAllowed
	}
	d.clients[c.ID()] = c
	return "Mimic", nil
}

func (d *driver) ClientDisconnected(c ftpserver.ClientContext) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.clients, c.ID())
}

func (d *driver) dropAll() {
	d.mu.Lock()
	d.closed = true
	list := make([]ftpserver.ClientContext, 0, len(d.clients))
	for _, c := range d.clients {
		list = append(list, c)
	}
	d.mu.Unlock()
	for _, c := range list {
		_ = c.Close()
	}
}

func (d *driver) AuthUser(c ftpserver.ClientContext, user, password string) (ftpserver.ClientDriver, error) {
	from := address(c.RemoteAddr())
	if !d.s.Login(from, user, password) {
		time.Sleep(time.Second)
		return nil, errNotAllowed
	}
	return &drop{Fs: nothing, s: d.s, from: from, c: c, sent: map[string]*sent{}}, nil
}

func (d *driver) GetTLSConfig() (*tls.Config, error) { return nil, nil } //nolint:nilnil // UNM2000 only speaks plain FTP

// nothing refuses whatever drop does not answer.
var nothing = afero.NewReadOnlyFs(afero.NewMemMapFs())

// drop is a folder where one only puts things. It shows just what this connection sent, because some
// senders check the size afterwards.
type drop struct {
	afero.Fs
	s    *unm.Service
	from netip.Addr
	c    ftpserver.ClientContext

	mu   sync.Mutex
	sent map[string]*sent
}

type sent struct {
	id, size int64
	name     string
	at       time.Time
}

func (f *sent) Name() string       { return f.name }
func (f *sent) Size() int64        { return f.size }
func (f *sent) Mode() fs.FileMode  { return 0o200 }
func (f *sent) ModTime() time.Time { return f.at }
func (f *sent) IsDir() bool        { return false }
func (f *sent) Sys() any           { return nil }

type folder struct{ sent }

func (f *folder) Mode() fs.FileMode { return fs.ModeDir | 0o300 }
func (f *folder) IsDir() bool       { return true }

// Stat accepts any folder that the sender wants to enter, because the folder is only part of the name.
func (d *drop) Stat(name string) (os.FileInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if f := d.sent[name]; f != nil {
		return f, nil
	}
	switch d.c.GetLastCommand() {
	case "CWD", "XCWD", "CDUP", "LIST", "NLST", "MLSD":
		return &folder{sent{name: path.Base(name)}}, nil
	}
	return nil, fs.ErrNotExist
}

func (d *drop) Mkdir(string, os.FileMode) error            { return nil }
func (d *drop) MkdirAll(string, os.FileMode) error         { return nil }
func (d *drop) Chtimes(string, time.Time, time.Time) error { return nil }

func (d *drop) ReadDir(name string) ([]os.FileInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	list := []os.FileInfo{}
	for p, f := range d.sent {
		if path.Dir(p) == name {
			list = append(list, f)
		}
	}
	return list, nil
}

// Rename only reaches what this connection sent.
func (d *drop) Rename(from, to string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	f := d.sent[from]
	if f == nil {
		return fs.ErrNotExist
	}
	if err := d.s.Rename(f.id, to); err != nil {
		return err
	}
	delete(d.sent, from)
	d.sent[to] = &sent{f.id, f.size, path.Base(to), f.at}
	return nil
}

// GetHandle only accepts a whole new file. A sender that cannot continue one starts it again.
func (d *drop) GetHandle(name string, flags int, offset int64) (ftpserver.FileTransfer, error) {
	if flags&os.O_WRONLY == 0 || flags&os.O_APPEND != 0 || offset != 0 || strings.HasSuffix(name, "/") {
		return nil, errNotAllowed
	}
	u, err := d.s.Receive(d.from, name)
	if err != nil {
		return nil, errNotStored
	}
	return &transfer{d: d, name: name, u: u}, nil
}

type transfer struct {
	d      *drop
	name   string
	u      *unm.Upload
	failed error
}

func (t *transfer) Write(p []byte) (int, error)  { return t.u.Write(p) }
func (*transfer) Read([]byte) (int, error)       { return 0, io.EOF }
func (*transfer) Seek(int64, int) (int64, error) { return 0, errNotAllowed }
func (t *transfer) TransferError(err error)      { t.failed = err }

func (t *transfer) Close() error {
	id, size, err := t.u.Finish(t.failed)
	if err != nil {
		return errNotStored
	}
	t.d.mu.Lock()
	defer t.d.mu.Unlock()
	t.d.sent[t.name] = &sent{id, size, path.Base(t.name), time.Now()}
	return nil
}
