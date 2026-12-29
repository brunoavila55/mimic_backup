package backup

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/audit"
	"mimic/internal/network/backup/importtext"
	"mimic/internal/network/queue"
	"mimic/internal/network/redact"
	"mimic/internal/network/store"
)

// Invalid is a safe validation message for the operator.
type Invalid string

func (e Invalid) Error() string { return string(e) }

// Service owns the original data boundary and backup mutations.
type Service struct {
	db           *pgxpool.Pool
	engine       *redact.Engine
	key, hmacKey []byte
	maxBytes     int64
}

// New uses the application keys for authenticated storage and stable masks.
func New(db *pgxpool.Pool, key, hmacKey []byte, maxBytes int64) *Service {
	return &Service{db, redact.New(hmacKey), key, hmacKey, maxBytes}
}

type change struct {
	*store.Queries
	cipher.AEAD
	user int64
}

func (s *Service) mutate(ctx context.Context, user int64, fn func(change) error) error {
	if len(s.key) != 32 {
		return errors.New("invalid backup key length")
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return fmt.Errorf("initialize backup cipher: %w", err)
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return fmt.Errorf("initialize backup GCM: %w", err)
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.LockBackupChanges(ctx); err != nil {
			return fmt.Errorf("lock backup changes: %w", err)
		}
		return fn(change{q, gcm, user})
	})
}

func (c change) log(ctx context.Context, action string, id int64) error {
	return audit.Log(ctx, c.Queries, audit.Actor{UserID: c.user}, action, strconv.FormatInt(id, 10), nil)
}

func (c change) encrypt(data, aad []byte) []byte {
	return c.Seal(nil, nil, data, aad) //nolint:gosec // NewGCMWithRandomNonce requires nil and prepends a fresh nonce.
}

func originalAAD(id int64) []byte     { return []byte(fmt.Sprintf("backups/%d/original", id)) }
func cleanLines(text string) []string { return strings.Split(strings.TrimSuffix(text, "\n"), "\n") }

func (c change) original(b store.Backup) ([]string, error) {
	if len(b.OriginalEncrypted) < c.Overhead() {
		return nil, errors.New("truncated backup")
	}
	raw, err := c.Open(nil, nil, b.OriginalEncrypted, originalAAD(b.ID))
	if err != nil {
		return nil, fmt.Errorf("open original: %w", err)
	}
	text, err := importtext.Normalize(b.Filename, raw, int64(len(raw)))
	if err != nil {
		return nil, err
	}
	lines := cleanLines(text)
	if len(lines) != int(b.LineCount) {
		return nil, errors.New("backup line count changed")
	}
	return lines, nil
}

// UploadResult reports the disposition of this file, including duplicates.
type UploadResult struct {
	Outcome string  `json:"outcome"`
	Backup  Summary `json:"backup"`
}

// CreateDevice is the optional new device in a manual assignment.
type CreateDevice struct {
	Name   string `json:"name"`
	Role   string `json:"role"`
	SiteID *int64 `json:"site_id"`
	Vendor string `json:"vendor"`
}

// Choice specifies either a known device or a new one.
type Choice struct {
	DeviceID *int64        `json:"device_id"`
	Create   *CreateDevice `json:"create"`
}

var validRole = regexp.MustCompile(`^(?:core|borda|bng|cgnat|acesso|olt|switch|cpe|outro)$`)

func (c change) create(ctx context.Context, in CreateDevice, vendor string) (*int64, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Role == "" {
		in.Role = "outro"
	}
	if in.Vendor == "" {
		in.Vendor = vendor
	}
	if in.Name == "" || !validRole.MatchString(in.Role) {
		return nil, Invalid("Informe o nome e uma função válida para o equipamento.")
	}
	id, err := c.CreateBackupDevice(ctx, store.CreateBackupDeviceParams{Name: in.Name, Role: in.Role, SiteID: in.SiteID, Vendor: in.Vendor})
	if err != nil {
		return nil, err
	}
	return &id, c.log(ctx, "equipamento_criado", id)
}

func (c change) version(ctx context.Context, id *int64, d identity, hash []byte) (int32, int64, error) {
	if id == nil {
		return 1, 0, nil
	}
	_, err := c.FillBackupDevice(ctx, store.FillBackupDeviceParams{ID: *id, Vendor: d.vendor, Model: d.model, Serial: d.serial, OsVersion: d.version, Hostname: d.hostname})
	if err != nil {
		return 0, 0, err
	}
	prev, err := c.LatestBackupVersion(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 1, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	if bytes.Equal(prev.Sha256, hash) {
		return prev.Version, prev.ID, nil
	}
	return prev.Version + 1, 0, nil
}

func (c change) finish(ctx context.Context, id int64, duplicate bool, out *UploadResult) error {
	if !duplicate {
		if _, err := c.release(ctx, id, false); err != nil {
			return err
		}
	}
	b, err := Get(ctx, c.Queries, id)
	if err != nil {
		return err
	}
	out.Backup = b
	switch {
	case duplicate:
		out.Outcome = "sem_mudanca"
	case b.Device == nil:
		out.Outcome = "precisa_escolher"
	case b.Version == 1:
		out.Outcome = "novo"
	default:
		out.Outcome = "nova_versao"
	}
	return nil
}

// Upload validates a single export and stores the exact original bytes encrypted.
func (s *Service) Upload(ctx context.Context, user int64, filename string, raw []byte, device *int64) (UploadResult, error) {
	return s.store(ctx, user, filename, raw, device, "")
}

// Import stores a configuration that Mimic collected over SSH. It goes through the same cleaning,
// masking and release gate as an upload. vendor is used when the text does not tell it.
func (s *Service) Import(ctx context.Context, device int64, filename, vendor, text string) (UploadResult, error) {
	return s.store(ctx, 0, filename, []byte(text), &device, vendor)
}

func (s *Service) store(ctx context.Context, user int64, filename string, raw []byte, device *int64, vendor string) (UploadResult, error) {
	var out UploadResult
	text, err := importtext.Normalize(filename, raw, s.maxBytes)
	if err != nil {
		return out, err
	}
	lines := cleanLines(text)
	hash := digest(lines)
	err = s.mutate(ctx, user, func(c change) error {
		rules, err := c.rules(ctx)
		if err != nil {
			return err
		}
		result := s.engine.Apply(lines, rules.forBackup(0))
		masked := strings.Join(result.Lines, "\n")
		d := identify(masked)
		if d.vendor == "" {
			d.vendor = vendor
		}
		action, by := "backup_enviado", &user
		if user == 0 {
			action, by = "backup_importado", nil
		}
		candidates := []DeviceRef{}
		if device == nil {
			options, err := c.BackupDeviceOptions(ctx)
			if err != nil {
				return err
			}
			var create bool
			device, create, candidates = match(d, filename, options)
			if create {
				device, err = c.create(ctx, CreateDevice{Name: d.hostname, Role: SuggestRole(d.hostname)}, d.vendor)
				if err != nil {
					return err
				}
			}
		}
		v, id, err := c.version(ctx, device, d, hash)
		if err != nil {
			return err
		}
		duplicate := id != 0
		if !duplicate {
			refs, _ := json.Marshal(candidates)
			masks, _ := json.Marshal(result.Masks)
			warnings, _ := json.Marshal(result.Suspicions)
			id, err = c.InsertBackup(ctx, store.InsertBackupParams{DeviceID: device, Version: v, Filename: filename, Vendor: d.vendor,
				Hostname: d.hostname, DeviceCandidates: refs, UploadedBy: by, Sha256: hash, MaskedText: masked,
				LineCount: int32(len(lines)), Masks: masks, Suspicions: warnings})
			if err != nil {
				return err
			}
			if err := c.SealBackup(ctx, store.SealBackupParams{ID: id, OriginalEncrypted: c.encrypt(raw, originalAAD(id))}); err != nil {
				return err
			}
		}
		if err := c.log(ctx, action, id); err != nil {
			return err
		}
		return c.finish(ctx, id, duplicate, &out)
	})
	return out, err
}

// Assign resolves a previously ambiguous upload, including late deduplication.
func (s *Service) Assign(ctx context.Context, user, id int64, in Choice) (UploadResult, error) {
	var out UploadResult
	if (in.DeviceID == nil) == (in.Create == nil) {
		return out, Invalid("Escolha um equipamento existente ou crie um novo.")
	}
	err := s.mutate(ctx, user, func(c change) error {
		b, err := c.LoadBackupForReview(ctx, id)
		if err != nil {
			return err
		}
		if b.DeviceID != nil {
			return Invalid("Este arquivo já está associado a um equipamento.")
		}
		d := identify(b.MaskedText)
		d.vendor = b.Vendor
		if in.Create != nil {
			if in.Create.Vendor != "" {
				d.vendor = strings.TrimSpace(in.Create.Vendor)
			}
			in.DeviceID, err = c.create(ctx, *in.Create, d.vendor)
			if err != nil {
				return err
			}
		}
		v, prev, err := c.version(ctx, in.DeviceID, d, b.Sha256)
		if err != nil {
			return err
		}
		if prev != 0 {
			err = c.DropDuplicateUpload(ctx, id)
			id = prev
		} else {
			err = c.AssignBackupDevice(ctx, store.AssignBackupDeviceParams{ID: id, DeviceID: in.DeviceID, Version: v, Vendor: d.vendor})
		}
		if err != nil {
			return err
		}
		if err := c.log(ctx, "backup_associado", id); err != nil {
			return err
		}
		return c.finish(ctx, id, prev != 0, &out)
	})
	return out, err
}

func (c change) release(ctx context.Context, id int64, manual bool) (bool, error) {
	n, err := c.ReleaseBackup(ctx, store.ReleaseBackupParams{ID: id, Actor: c.user, Manual: manual})
	if err != nil || n == 0 {
		return false, err
	}
	if err := queue.Enqueue(ctx, c.Queries, id); err != nil {
		return false, err
	}
	return true, c.log(ctx, "backup_liberado", id)
}

// Release explicitly approves this file and eligible files of its known vendor.
func (s *Service) Release(ctx context.Context, user, id int64) ([]int64, error) {
	released := []int64{}
	err := s.mutate(ctx, user, func(c change) error {
		b, err := Get(ctx, c.Queries, id)
		if err != nil {
			return err
		}
		if b.Device == nil {
			return Invalid("Escolha o equipamento antes de liberar o arquivo.")
		}
		if device, err := c.GetDevice(ctx, b.Device.ID); err != nil {
			return err
		} else if !device.AiVisible {
			return Invalid("Este equipamento está oculto da IA. Marque Mostrar para a IA em Editar, na ficha dele, antes de liberar o arquivo.")
		}
		if b.Vendor != "" {
			if err := c.ApproveBackupVendor(ctx, store.ApproveBackupVendorParams{Vendor: b.Vendor, ApprovedBy: user}); err != nil {
				return err
			}
		}
		// Include a manually accepted warning in version order as well.
		// Queue insertion must see the newest version last.
		ids, err := c.PendingVendorBackups(ctx, store.PendingVendorBackupsParams{ID: id, Vendor: b.Vendor})
		if err != nil {
			return err
		}
		for _, bid := range ids {
			ok, err := c.release(ctx, bid, bid == id)
			if err != nil {
				return err
			}
			if ok {
				released = append(released, bid)
			}
		}
		return nil
	})
	return released, err
}

// SetVendor re-evaluates the release gate if a signature was incorrect.
func (s *Service) SetVendor(ctx context.Context, user, id int64, vendor string) error {
	return s.mutate(ctx, user, func(c change) error {
		b, err := Get(ctx, c.Queries, id)
		if err != nil {
			return err
		}
		vendor = strings.TrimSpace(vendor)
		if b.Vendor != vendor {
			if err := c.CorrectBackupVendor(ctx, store.CorrectBackupVendorParams{ID: id, Vendor: vendor}); err != nil {
				return err
			}
			if err := c.HoldBackup(ctx, id); err != nil {
				return err
			}
			if _, err := c.release(ctx, id, false); err != nil {
				return err
			}
		}
		return c.log(ctx, "marca_corrigida", id)
	})
}
