// Package nodes brings Mimic's inventory and SSH backups to the network map.
package nodes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/backup"
	"mimic/internal/network/backup/importtext"
	"mimic/internal/network/store"
	"mimic/pkg/crypto"
)

// Every is how soon a new node or backup shows up on the map.
const Every = 20 * time.Second

// Sync copies from Mimic. It only reads Mimic's tables.
type Sync struct {
	mu      sync.Mutex // one linking at a time, from the clock or from a form
	q       *store.Queries
	backups *backup.Service
	log     *slog.Logger
}

// New creates a Sync.
func New(db *pgxpool.Pool, backups *backup.Service, log *slog.Logger) *Sync {
	return &Sync{q: store.New(db), backups: backups, log: log}
}

// Run synchronizes until ctx ends.
func (s *Sync) Run(ctx context.Context) {
	t := time.NewTicker(Every)
	defer t.Stop()
	for {
		if err := s.Once(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("sync nodes", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Link gives each node its device, without importing backups.
func (s *Sync) Link(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.q.DetachDeletedNodes(ctx); err != nil {
		return fmt.Errorf("detach deleted nodes: %w", err)
	}
	list, err := s.q.NodesWithoutDevice(ctx)
	if err != nil {
		return fmt.Errorf("list new nodes: %w", err)
	}
	var errs []error
	for _, n := range list {
		if err := s.link(ctx, n); err != nil {
			errs = append(errs, fmt.Errorf("node %d: %w", n.ID, err))
		}
	}
	if err := s.q.FollowNodeNames(ctx); err != nil {
		errs = append(errs, fmt.Errorf("follow names: %w", err))
	}
	return errors.Join(errs...)
}

// Once links nodes to devices and imports the newest backup of each one.
func (s *Sync) Once(ctx context.Context) error {
	var errs []error
	if err := s.Link(ctx); err != nil {
		errs = append(errs, err)
	}
	pending, err := s.q.PendingNodeBackups(ctx)
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("list new backups: %w", err))...)
	}
	for _, p := range pending {
		if err := s.importBackup(ctx, p); err != nil {
			errs = append(errs, fmt.Errorf("backup %d: %w", p.NodeBackupID, err))
		}
	}
	// After the import, which fills what the text itself tells.
	if err := s.q.FollowNodeFacts(ctx); err != nil {
		errs = append(errs, fmt.Errorf("follow facts: %w", err))
	}
	return errors.Join(errs...)
}

func (s *Sync) link(ctx context.Context, n store.NodesWithoutDeviceRow) error {
	name := strings.TrimSpace(n.Name)
	if name == "" {
		name = fmt.Sprintf("Node %d", n.ID)
	}
	if adopted, err := s.q.AdoptDevice(ctx, store.AdoptDeviceParams{NodeID: n.ID, Name: name, AiVisible: n.AiVisible}); err != nil {
		return err
	} else if adopted > 0 {
		if !n.AiVisible {
			return s.q.HoldHiddenBackups(ctx) // files sent before it had SSH
		}
		return nil
	}
	p := store.CreateNodeDeviceParams{Name: name, Vendor: n.Vendor, Role: backup.SuggestRole(name), NodeID: n.ID, NodeName: n.Name, AiVisible: n.AiVisible}
	// "General" is Mimic's default group, so it says nothing about the place.
	if g := strings.TrimSpace(n.Site); g != "" && !strings.EqualFold(g, "General") {
		id, err := s.q.EnsureSite(ctx, g)
		if err != nil {
			return fmt.Errorf("site: %w", err)
		}
		p.SiteID = &id
	}
	created, err := s.q.CreateNodeDevice(ctx, p)
	if err == nil && created == 0 {
		// Mimic accepts repeated names. The map does not.
		p.Name = fmt.Sprintf("%s (node %d)", name, n.ID)
		_, err = s.q.CreateNodeDevice(ctx, p)
	}
	return err
}

func (s *Sync) importBackup(ctx context.Context, p store.PendingNodeBackupsRow) error {
	text, err := s.q.NodeBackupConfig(ctx, p.NodeBackupID)
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
	if text, err = crypto.OpenText(text); err != nil {
		return err
	}
	_, err = s.backups.Import(ctx, p.DeviceID, p.Name+".txt", p.Vendor, text)
	var bad importtext.Rejection
	if errors.As(err, &bad) {
		// The same file would fail forever. The next backup is a new chance.
		s.log.Warn("backup not imported", "device", p.DeviceID, "node_backup", p.NodeBackupID, "reason", bad.Error())
	} else if err != nil {
		return err
	}
	return s.q.MarkNodeBackup(ctx, store.MarkNodeBackupParams{ID: p.DeviceID, NodeBackupID: p.NodeBackupID})
}
