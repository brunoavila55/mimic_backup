// Package network adds to Mimic a map of the network, the review of configurations and the
// connection with AI apps through MCP. It never talks to devices: it reads the backups that
// Mimic collected and files sent by people, and shows fixes as text for someone to apply.
package network

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	httpapi "mimic/internal/network/api"
	"mimic/internal/network/auth"
	"mimic/internal/network/backup"
	"mimic/internal/network/diagnostics"
	"mimic/internal/network/ipam"
	"mimic/internal/network/mcpserver"
	"mimic/internal/network/metrics"
	"mimic/internal/network/monitor"
	"mimic/internal/network/nodes"
	"mimic/internal/network/queue"
	"mimic/internal/network/store"
	"mimic/internal/network/unm"
	"mimic/pkg/crypto"
)

// maxUpload stays below the body limit of Mimic's HTTP server (8 MB).
const maxUpload = 7 << 20

// Module is the running network module.
type Module struct {
	API    http.Handler // behind Mimic's login, see api.WithUser
	Public http.Handler // /mcp, /oauth/* and /.well-known/* and /tv/data

	db    *pgxpool.Pool
	files *backup.Service
	nodes *nodes.Sync
	ipam  *ipam.Service
	log   *slog.Logger
	done  sync.WaitGroup
}

// key reads an override in base64 or derives the key from SECRET_KEY. The override exists to
// bring data from a standalone Tiiv Network install, which had its own keys.
func key(env, purpose string) ([]byte, error) {
	if v := strings.TrimSpace(os.Getenv(env)); v != "" {
		k, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(k) != sha256.Size {
			return nil, fmt.Errorf("%s must have 32 bytes in base64", env)
		}
		return k, nil
	}
	return crypto.DeriveKey(purpose)
}

func baseURL(log *slog.Logger) (string, error) {
	v := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_ORIGIN")), "/")
	if v == "" {
		log.Warn("APP_ORIGIN is not set: AI apps can only connect from this machine")
		return "http://localhost:" + cmpOr(os.Getenv("PORT"), "3000"), nil
	}
	if u, err := url.Parse(v); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.Path != "" {
		return "", errors.New("APP_ORIGIN must be only scheme and host, like https://mimic.example.com")
	}
	return v, nil
}

func cmpOr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// New applies the migrations and starts the synchronization with Mimic's nodes, until ctx ends.
// device is how Mimic enters a device to read it, host how it pings and tells people, and snmp and
// zabbix how it reads measures: this module never does it by itself. ftp receives the backups of UNM2000.
func New(ctx context.Context, dsn string, device diagnostics.Device, host monitor.Host, snmp metrics.Reader, zabbix metrics.Zabbix, ftp unm.FTP) (*Module, error) {
	log := slog.Default().With("module", "network")
	base, err := baseURL(log)
	if err != nil {
		return nil, err
	}
	encryption, err1 := key("NETWORK_ENCRYPTION_KEY", "mimic/network/originals")
	redaction, err2 := key("NETWORK_REDACTION_KEY", "mimic/network/redaction")
	tokens, err3 := crypto.DeriveKey("mimic/network/tokens")
	received, err4 := crypto.DeriveKey("mimic/network/unm")
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return nil, err
	}
	if err := store.Migrate(ctx, dsn); err != nil {
		return nil, err
	}
	db, err := store.Open(ctx, dsn)
	if err != nil {
		return nil, err
	}
	queue.SetDiff(func(old, current []string) (removed, added []int) {
		for _, h := range backup.Diff(old, current, 0) {
			for _, line := range h.Lines {
				switch line.Op {
				case "-":
					removed = append(removed, *line.OldLine)
				case "+":
					added = append(added, *line.NewLine)
				}
			}
		}
		return removed, added
	})
	service := auth.NewService(db, tokens)
	backups := backup.New(db, encryption, redaction, maxUpload)
	diagnose := diagnostics.New(backups, device)
	pings := monitor.New(db, host, log)
	measures := metrics.New(db, snmp, zabbix, log)
	fromUNM := unm.New(db, received, filepath.Join(cmpOr(os.Getenv("DATA_DIR"), "data"), "unm"), ftp, log)
	srv := &httpapi.Server{
		Cfg: &httpapi.Config{AppBaseURL: base, EncryptionKey: encryption, RedactionHMACKey: redaction, MaxUploadBytes: maxUpload},
		DB:  db, Q: store.New(db), Auth: service, Log: log, MCP: mcpserver.New(db, service, base, diagnose, zabbix), Zabbix: zabbix,
		Confirm: diagnose.Confirm, Neighbors: diagnose.Neighbors, PingProblem: pings.Problem,
		ReadMetrics: func(devices []int64) error { return measures.Start(ctx, devices) },
		IPAM:        ipam.New(ctx, db),
		UNM:         fromUNM, UNMPort: cmpOr(os.Getenv("FTP_PORT"), "2121"),
	}
	m := &Module{API: srv.API(), Public: srv.Public(), db: db, files: backups, log: log, ipam: srv.IPAM}
	m.nodes = nodes.New(db, backups, log)
	m.done.Go(func() {
		n, err := backups.Remask(ctx)
		if err != nil && ctx.Err() == nil {
			log.Error("remask stored files", "error", err)
		}
		if n > 0 {
			log.Info("stored files masked again", "count", n)
		}
	})
	m.done.Go(func() { m.nodes.Run(ctx) })
	m.done.Go(func() { pings.Run(ctx) })
	m.done.Go(func() { measures.Run(ctx) })
	m.done.Go(func() { fromUNM.Run(ctx) })
	m.done.Go(func() { m.sweep(ctx, service, log) })
	return m, nil
}

// HideSecrets returns a configuration without its passwords, for who may not see them.
func (m *Module) HideSecrets(ctx context.Context, config string) (string, error) {
	return m.files.Hide(ctx, config)
}

// NodesChanged links new nodes to devices now, so what was just saved is already on the list.
// An error is only logged, because the synchronization tries again soon.
func (m *Module) NodesChanged(ctx context.Context) {
	if err := m.nodes.Link(ctx); err != nil {
		m.log.Error("link nodes", "error", err)
	}
}

// sweep returns abandoned readings to the queue and removes what expired.
func (m *Module) sweep(ctx context.Context, service *auth.Service, log *slog.Logger) {
	q := store.New(m.db)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for n := 0; ; n++ {
		err := q.QueueExpire(ctx)
		if n%60 == 0 {
			err = errors.Join(err, service.CleanOAuth(ctx))
		}
		if err != nil && ctx.Err() == nil {
			log.Error("sweep", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Close waits for the background work. Cancel the context given to New first.
func (m *Module) Close() {
	m.done.Wait()
	m.ipam.Wait()
	m.db.Close()
}
