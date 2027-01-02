// Package topology manages links and paths of the network map.
package topology

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/audit"
	"mimic/internal/network/queue"
	"mimic/internal/network/store"
)

// Errors shown to the user or to Claude Code.
var (
	ErrSameDevice        = errors.New("uma ligação precisa de dois equipamentos diferentes")
	ErrDuplicateLink     = errors.New("esta ligação já existe")
	ErrLinkConfirmed     = errors.New("a ligação já foi confirmada pelo usuário e não pode ser alterada por aqui")
	ErrDuplicatePath     = errors.New("já existe um caminho com este nome")
	ErrPathTooShort      = errors.New("um caminho precisa de pelo menos dois equipamentos")
	ErrDeviceNotFound    = errors.New("equipamento não encontrado")
	ErrLinkNotFound      = errors.New("ligação não encontrada")
	ErrPathNotFound      = errors.New("caminho não encontrado")
	ErrConsecutiveDevice = errors.New("um caminho não pode repetir o mesmo equipamento em passos seguidos")
	ErrMissingName       = errors.New("informe um nome para o caminho")
	ErrInvalidLinkKind   = errors.New("tipo de ligação inválido; escolha fibra, radio, cabo, transporte, vpn ou outro")
	ErrInvalidLinkRole   = errors.New("papel de ligação inválido; escolha principal, backup ou agregado")
	ErrInvalidLinkOrigin = errors.New("origem de ligação inválida; escolha usuario, claude_code ou deduzida")
	ErrInvalidLinkStatus = errors.New("situação de ligação inválida; escolha confirmada, sugerida ou rejeitada")
	ErrInvalidCapacity   = errors.New("a capacidade em Mbps precisa ser um número positivo")
	ErrInvalidPathKind   = errors.New("tipo de caminho inválido; escolha principal ou reserva")
	ErrInvalidOrder      = errors.New("a lista de caminhos para reordenar está inválida ou tem itens repetidos")
)

// LinkInput describes a link in any device order. Empty fields mean "not informed".
type LinkInput struct {
	DeviceA, DeviceB       int64
	InterfaceA, InterfaceB string
	Kind, Role, Note       string
	CapacityMbps           *int64
	Origin, Status, Reason string
}

// LinkPatch describes optional changes to an existing link. Nil fields are left untouched.
type LinkPatch struct {
	DeviceA         *int64
	DeviceB         *int64
	InterfaceA      *string
	InterfaceB      *string
	Kind            *string
	Role            *string
	CapacityMbpsSet bool
	CapacityMbps    *int64
	Note            *string
}

// PathInput describes a path by its devices in order.
type PathInput struct {
	Name, Kind, Note   string
	DeviceIDs          []int64
	CreateMissingLinks bool
	Origin             string // origin of the links created on the way
}

// PathPatch describes optional changes to an existing path. Nil fields are left untouched.
type PathPatch struct {
	Name               *string
	Kind               *string
	Note               *string
	DeviceIDs          []int64 // nil means keep existing hops
	CreateMissingLinks bool
	Origin             string
}

// Service changes the map. Every change is audited and keeps the reading queue order up to date.
type Service struct {
	db *pgxpool.Pool
	q  *store.Queries
}

// New creates a Service.
func New(db *pgxpool.Pool) *Service { return &Service{db: db, q: store.New(db)} }

// ValidLinkKind reports whether kind is an accepted link kind.
func ValidLinkKind(kind string) bool {
	switch kind {
	case "fibra", "radio", "cabo", "transporte", "vpn", "outro":
		return true
	}
	return false
}

// ValidLinkRole reports whether role is an accepted link role.
func ValidLinkRole(role string) bool {
	switch role {
	case "principal", "backup", "agregado":
		return true
	}
	return false
}

// ValidLinkOrigin reports whether origin is an accepted link origin.
func ValidLinkOrigin(origin string) bool {
	switch origin {
	case "usuario", "claude_code", "deduzida":
		return true
	}
	return false
}

// ValidLinkStatus reports whether status is an accepted link status.
func ValidLinkStatus(status string) bool {
	switch status {
	case "confirmada", "sugerida", "rejeitada":
		return true
	}
	return false
}

// ValidPathKind reports whether kind is an accepted path kind.
func ValidPathKind(kind string) bool {
	return kind == "principal" || kind == "reserva"
}

func canonicalPair(a, b int64, ifA, ifB string) (devA, devB int64, ifaceA, ifaceB string) {
	ifA, ifB = strings.TrimSpace(ifA), strings.TrimSpace(ifB)
	if a > b {
		return b, a, ifB, ifA
	}
	return a, b, ifA, ifB
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// CheckDevices returns ErrDeviceNotFound unless all of them exist.
func CheckDevices(ctx context.Context, q *store.Queries, ids []int64) error {
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return ErrDeviceNotFound
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			unique = append(unique, id)
		}
	}
	n, err := q.CountDevicesByIDs(ctx, unique)
	if err != nil {
		return fmt.Errorf("count devices: %w", err)
	}
	if int(n) != len(unique) {
		return ErrDeviceNotFound
	}
	return nil
}

func syncPairHops(ctx context.Context, q *store.Queries, devA, devB int64) error {
	if devA > devB {
		devA, devB = devB, devA
	}
	var bestID *int64
	id, err := q.FindBestLinkForPair(ctx, store.FindBestLinkForPairParams{DeviceAID: devA, DeviceBID: devB})
	if err == nil {
		bestID = &id
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("find best link for pair: %w", err)
	}
	if err := q.SyncPathHopsForPair(ctx, store.SyncPathHopsForPairParams{
		DeviceID:   devA,
		DeviceID_2: devB,
		LinkID:     bestID,
	}); err != nil {
		return fmt.Errorf("sync path hops: %w", err)
	}
	return nil
}

// CreateLink stores a link in canonical order (lower device id first, interfaces swapped along).
func (s *Service) CreateLink(ctx context.Context, act audit.Actor, in LinkInput) (store.Link, error) {
	if in.DeviceA <= 0 || in.DeviceB <= 0 {
		return store.Link{}, ErrDeviceNotFound
	}
	if in.DeviceA == in.DeviceB {
		return store.Link{}, ErrSameDevice
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "outro"
	}
	if !ValidLinkKind(kind) {
		return store.Link{}, ErrInvalidLinkKind
	}
	role := strings.TrimSpace(in.Role)
	if role == "" {
		role = "principal"
	}
	if !ValidLinkRole(role) {
		return store.Link{}, ErrInvalidLinkRole
	}
	origin := strings.TrimSpace(in.Origin)
	if origin == "" {
		origin = "usuario"
	}
	if !ValidLinkOrigin(origin) {
		return store.Link{}, ErrInvalidLinkOrigin
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "confirmada"
	}
	if !ValidLinkStatus(status) {
		return store.Link{}, ErrInvalidLinkStatus
	}
	if in.CapacityMbps != nil && *in.CapacityMbps <= 0 {
		return store.Link{}, ErrInvalidCapacity
	}

	devA, devB, ifA, ifB := canonicalPair(in.DeviceA, in.DeviceB, in.InterfaceA, in.InterfaceB)
	note := strings.TrimSpace(in.Note)
	reason := strings.TrimSpace(in.Reason)

	var out store.Link
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := CheckDevices(ctx, q, []int64{devA, devB}); err != nil {
			return err
		}
		existing, err := q.GetLinkByPairAndInterfaces(ctx, store.GetLinkByPairAndInterfacesParams{
			DeviceAID: devA, DeviceBID: devB, InterfaceA: ifA, InterfaceB: ifB,
		})
		switch {
		case err == nil:
			if status == "confirmada" && (existing.Status == "sugerida" || existing.Status == "rejeitada") {
				out, err = q.UpdateLink(ctx, store.UpdateLinkParams{
					ID:           existing.ID,
					DeviceAID:    devA,
					InterfaceA:   ifA,
					DeviceBID:    devB,
					InterfaceB:   ifB,
					Kind:         kind,
					Role:         role,
					CapacityMbps: in.CapacityMbps,
					Note:         note,
					Origin:       origin,
					Status:       "confirmada",
					Reason:       reason,
				})
				if err != nil {
					return fmt.Errorf("promote link: %w", err)
				}
				if err := syncPairHops(ctx, q, devA, devB); err != nil {
					return err
				}
				return audit.Log(ctx, q, act, "ligacao_criada", strconv.FormatInt(out.ID, 10), map[string]any{
					"device_a_id": devA, "device_b_id": devB, "status": out.Status, "promovida_de": existing.Status,
				})
			}
			return ErrDuplicateLink
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("lookup link: %w", err)
		}

		out, err = q.InsertLink(ctx, store.InsertLinkParams{
			DeviceAID:    devA,
			InterfaceA:   ifA,
			DeviceBID:    devB,
			InterfaceB:   ifB,
			Kind:         kind,
			Role:         role,
			CapacityMbps: in.CapacityMbps,
			Note:         note,
			Origin:       origin,
			Status:       status,
			Reason:       reason,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return ErrDuplicateLink
			}
			return fmt.Errorf("insert link: %w", err)
		}
		if err := syncPairHops(ctx, q, devA, devB); err != nil {
			return err
		}
		return audit.Log(ctx, q, act, "ligacao_criada", strconv.FormatInt(out.ID, 10), map[string]any{
			"device_a_id": devA, "device_b_id": devB, "status": out.Status,
		})
	})
	return out, err
}

// CompleteLink fills only the empty fields of an existing link. It is what Claude Code may do:
// it never changes a filled field, never downgrades or removes a confirmed link.
func (s *Service) CompleteLink(ctx context.Context, act audit.Actor, id int64, in LinkInput) (store.Link, error) {
	if in.Kind != "" && !ValidLinkKind(strings.TrimSpace(in.Kind)) {
		return store.Link{}, ErrInvalidLinkKind
	}
	if in.Role != "" && !ValidLinkRole(strings.TrimSpace(in.Role)) {
		return store.Link{}, ErrInvalidLinkRole
	}
	if in.Status != "" && !ValidLinkStatus(strings.TrimSpace(in.Status)) {
		return store.Link{}, ErrInvalidLinkStatus
	}
	if in.CapacityMbps != nil && *in.CapacityMbps <= 0 {
		return store.Link{}, ErrInvalidCapacity
	}

	var out store.Link
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cur, err := q.GetLink(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLinkNotFound
		}
		if err != nil {
			return fmt.Errorf("get link: %w", err)
		}

		ifA := strings.TrimSpace(in.InterfaceA)
		ifB := strings.TrimSpace(in.InterfaceB)
		if in.DeviceA != 0 && in.DeviceB != 0 && in.DeviceA == cur.DeviceBID && in.DeviceB == cur.DeviceAID {
			ifA, ifB = ifB, ifA
		}

		next := cur
		changed := false

		if next.InterfaceA == "" && ifA != "" {
			next.InterfaceA = ifA
			changed = true
		}
		if next.InterfaceB == "" && ifB != "" {
			next.InterfaceB = ifB
			changed = true
		}
		if k := strings.TrimSpace(in.Kind); next.Kind == "outro" && k != "" && k != "outro" {
			next.Kind = k
			changed = true
		}
		if next.CapacityMbps == nil && in.CapacityMbps != nil {
			v := *in.CapacityMbps
			next.CapacityMbps = &v
			changed = true
		}
		if n := strings.TrimSpace(in.Note); next.Note == "" && n != "" {
			next.Note = n
			changed = true
		}
		if r := strings.TrimSpace(in.Reason); next.Reason == "" && r != "" {
			next.Reason = r
			changed = true
		}
		if st := strings.TrimSpace(in.Status); st == "confirmada" && next.Status == "sugerida" {
			next.Status = "confirmada"
			changed = true
		}

		if !changed {
			out = cur
			return nil
		}

		out, err = q.UpdateLink(ctx, store.UpdateLinkParams{
			ID:           next.ID,
			DeviceAID:    next.DeviceAID,
			InterfaceA:   next.InterfaceA,
			DeviceBID:    next.DeviceBID,
			InterfaceB:   next.InterfaceB,
			Kind:         next.Kind,
			Role:         next.Role,
			CapacityMbps: next.CapacityMbps,
			Note:         next.Note,
			Origin:       next.Origin,
			Status:       next.Status,
			Reason:       next.Reason,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return ErrDuplicateLink
			}
			return fmt.Errorf("complete link: %w", err)
		}
		if cur.Status != out.Status {
			if err := syncPairHops(ctx, q, out.DeviceAID, out.DeviceBID); err != nil {
				return err
			}
		}
		return audit.Log(ctx, q, act, "ligacao_completada", strconv.FormatInt(out.ID, 10), map[string]any{
			"device_a_id": out.DeviceAID, "device_b_id": out.DeviceBID,
		})
	})
	return out, err
}

// UpdateLink updates fields of an existing link, keeping canonical device order.
func (s *Service) UpdateLink(ctx context.Context, act audit.Actor, id int64, patch LinkPatch) (store.Link, error) {
	if patch.Kind != nil && !ValidLinkKind(strings.TrimSpace(*patch.Kind)) {
		return store.Link{}, ErrInvalidLinkKind
	}
	if patch.Role != nil && !ValidLinkRole(strings.TrimSpace(*patch.Role)) {
		return store.Link{}, ErrInvalidLinkRole
	}
	if patch.CapacityMbpsSet && patch.CapacityMbps != nil && *patch.CapacityMbps <= 0 {
		return store.Link{}, ErrInvalidCapacity
	}

	var out store.Link
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cur, err := q.GetLink(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLinkNotFound
		}
		if err != nil {
			return fmt.Errorf("get link: %w", err)
		}

		devA, devB := cur.DeviceAID, cur.DeviceBID
		ifA, ifB := cur.InterfaceA, cur.InterfaceB
		if patch.DeviceA != nil {
			devA = *patch.DeviceA
		}
		if patch.DeviceB != nil {
			devB = *patch.DeviceB
		}
		if patch.InterfaceA != nil {
			ifA = *patch.InterfaceA
		}
		if patch.InterfaceB != nil {
			ifB = *patch.InterfaceB
		}
		if devA <= 0 || devB <= 0 {
			return ErrDeviceNotFound
		}
		if devA == devB {
			return ErrSameDevice
		}
		devA, devB, ifA, ifB = canonicalPair(devA, devB, ifA, ifB)

		if devA != cur.DeviceAID || devB != cur.DeviceBID {
			if err := CheckDevices(ctx, q, []int64{devA, devB}); err != nil {
				return err
			}
		}

		kind := cur.Kind
		if patch.Kind != nil {
			kind = strings.TrimSpace(*patch.Kind)
		}
		role := cur.Role
		if patch.Role != nil {
			role = strings.TrimSpace(*patch.Role)
		}
		capMbps := cur.CapacityMbps
		if patch.CapacityMbpsSet {
			capMbps = patch.CapacityMbps
		}
		note := cur.Note
		if patch.Note != nil {
			note = strings.TrimSpace(*patch.Note)
		}

		out, err = q.UpdateLink(ctx, store.UpdateLinkParams{
			ID:           cur.ID,
			DeviceAID:    devA,
			InterfaceA:   ifA,
			DeviceBID:    devB,
			InterfaceB:   ifB,
			Kind:         kind,
			Role:         role,
			CapacityMbps: capMbps,
			Note:         note,
			Origin:       cur.Origin,
			Status:       cur.Status,
			Reason:       cur.Reason,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return ErrDuplicateLink
			}
			return fmt.Errorf("update link: %w", err)
		}
		if cur.DeviceAID != out.DeviceAID || cur.DeviceBID != out.DeviceBID {
			if err := syncPairHops(ctx, q, cur.DeviceAID, cur.DeviceBID); err != nil {
				return err
			}
		}
		if err := syncPairHops(ctx, q, out.DeviceAID, out.DeviceBID); err != nil {
			return err
		}
		return audit.Log(ctx, q, act, "ligacao_atualizada", strconv.FormatInt(out.ID, 10), map[string]any{
			"device_a_id": out.DeviceAID, "device_b_id": out.DeviceBID,
		})
	})
	return out, err
}

// DeleteLink removes a link and refreshes affected path hops.
func (s *Service) DeleteLink(ctx context.Context, act audit.Actor, id int64) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cur, err := q.GetLink(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLinkNotFound
		}
		if err != nil {
			return fmt.Errorf("get link: %w", err)
		}
		if _, err := q.DeleteLink(ctx, id); err != nil {
			return fmt.Errorf("delete link: %w", err)
		}
		if err := syncPairHops(ctx, q, cur.DeviceAID, cur.DeviceBID); err != nil {
			return err
		}
		return audit.Log(ctx, q, act, "ligacao_removida", strconv.FormatInt(id, 10), map[string]any{
			"device_a_id": cur.DeviceAID, "device_b_id": cur.DeviceBID,
		})
	})
}

// ConfirmLink marks a link as confirmed and updates path hop bindings.
func (s *Service) ConfirmLink(ctx context.Context, act audit.Actor, id int64) (store.Link, error) {
	return s.setLinkStatus(ctx, act, id, "confirmada", "ligacao_confirmada")
}

// RejectLink marks a link as rejected so suggestions on the same pair and interfaces do not return.
func (s *Service) RejectLink(ctx context.Context, act audit.Actor, id int64) (store.Link, error) {
	return s.setLinkStatus(ctx, act, id, "rejeitada", "ligacao_rejeitada")
}

func (s *Service) setLinkStatus(ctx context.Context, act audit.Actor, id int64, status, action string) (store.Link, error) {
	var out store.Link
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		out, err = q.SetLinkStatus(ctx, store.SetLinkStatusParams{ID: id, Status: status})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLinkNotFound
		}
		if err != nil {
			return fmt.Errorf("set link status: %w", err)
		}
		if err := syncPairHops(ctx, q, out.DeviceAID, out.DeviceBID); err != nil {
			return err
		}
		return audit.Log(ctx, q, act, action, strconv.FormatInt(out.ID, 10), map[string]any{
			"device_a_id": out.DeviceAID, "device_b_id": out.DeviceBID, "status": status,
		})
	})
	return out, err
}

func validatePathDevices(deviceIDs []int64) error {
	if len(deviceIDs) < 2 {
		return ErrPathTooShort
	}
	for i, id := range deviceIDs {
		if id <= 0 {
			return ErrDeviceNotFound
		}
		if i > 0 && deviceIDs[i-1] == id {
			return ErrConsecutiveDevice
		}
	}
	return nil
}

func writePathHops(ctx context.Context, q *store.Queries, act audit.Actor, pathID int64, deviceIDs []int64, createMissing bool, origin string) error {
	if origin == "" {
		origin = "usuario"
	}
	for i, devID := range deviceIDs {
		var linkID *int64
		if i < len(deviceIDs)-1 {
			a, b := devID, deviceIDs[i+1]
			if a > b {
				a, b = b, a
			}
			foundID, err := q.FindBestLinkForPair(ctx, store.FindBestLinkForPairParams{DeviceAID: a, DeviceBID: b})
			switch {
			case err == nil:
				linkID = &foundID
			case errors.Is(err, pgx.ErrNoRows):
				if createMissing {
					created, err := ensureConfirmedPairLink(ctx, q, act, a, b, origin)
					if err != nil {
						return err
					}
					linkID = &created.ID
				}
			default:
				return fmt.Errorf("find link for hop: %w", err)
			}
		}
		if err := q.InsertPathHop(ctx, store.InsertPathHopParams{
			PathID:   pathID,
			Position: int32(i),
			DeviceID: devID,
			LinkID:   linkID,
		}); err != nil {
			return fmt.Errorf("insert path hop: %w", err)
		}
	}
	return nil
}

// ensureConfirmedPairLink creates a confirmed link without interfaces for (a, b),
// or promotes an existing suggested/rejected interface-less link for (a, b).
func ensureConfirmedPairLink(ctx context.Context, q *store.Queries, act audit.Actor, a, b int64, origin string) (store.Link, error) {
	existing, err := q.GetLinkByPairAndInterfaces(ctx, store.GetLinkByPairAndInterfacesParams{
		DeviceAID: a, DeviceBID: b, InterfaceA: "", InterfaceB: "",
	})
	if err == nil {
		if existing.Status == "confirmada" {
			return existing, nil
		}
		updated, err := q.UpdateLink(ctx, store.UpdateLinkParams{
			ID:           existing.ID,
			DeviceAID:    a,
			InterfaceA:   "",
			DeviceBID:    b,
			InterfaceB:   "",
			Kind:         "outro",
			Role:         "principal",
			CapacityMbps: nil,
			Note:         existing.Note,
			Origin:       origin,
			Status:       "confirmada",
			Reason:       "",
		})
		if err != nil {
			return store.Link{}, fmt.Errorf("promote missing link: %w", err)
		}
		if err := audit.Log(ctx, q, act, "ligacao_criada", strconv.FormatInt(updated.ID, 10), map[string]any{
			"device_a_id": a, "device_b_id": b, "via_caminho": true,
		}); err != nil {
			return store.Link{}, err
		}
		return updated, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return store.Link{}, fmt.Errorf("lookup missing link: %w", err)
	}
	created, err := q.InsertLink(ctx, store.InsertLinkParams{
		DeviceAID:    a,
		InterfaceA:   "",
		DeviceBID:    b,
		InterfaceB:   "",
		Kind:         "outro",
		Role:         "principal",
		CapacityMbps: nil,
		Note:         "",
		Origin:       origin,
		Status:       "confirmada",
		Reason:       "",
	})
	if err != nil {
		return store.Link{}, fmt.Errorf("insert missing link: %w", err)
	}
	if err := audit.Log(ctx, q, act, "ligacao_criada", strconv.FormatInt(created.ID, 10), map[string]any{
		"device_a_id": a, "device_b_id": b, "via_caminho": true,
	}); err != nil {
		return store.Link{}, err
	}
	return created, nil
}

// CreatePath stores a path at the end of the order of its kind.
func (s *Service) CreatePath(ctx context.Context, act audit.Actor, in PathInput) (store.Path, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return store.Path{}, ErrMissingName
	}
	kind := strings.TrimSpace(in.Kind)
	if !ValidPathKind(kind) {
		return store.Path{}, ErrInvalidPathKind
	}
	origin := strings.TrimSpace(in.Origin)
	if origin == "" {
		origin = "usuario"
	}
	if !ValidLinkOrigin(origin) {
		return store.Path{}, ErrInvalidLinkOrigin
	}
	if err := validatePathDevices(in.DeviceIDs); err != nil {
		return store.Path{}, err
	}

	var out store.Path
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := CheckDevices(ctx, q, in.DeviceIDs); err != nil {
			return err
		}
		pos, err := q.NextPathPosition(ctx, kind)
		if err != nil {
			return fmt.Errorf("next path position: %w", err)
		}
		out, err = q.InsertPath(ctx, store.InsertPathParams{
			Name:     name,
			Kind:     kind,
			Position: pos,
			Note:     strings.TrimSpace(in.Note),
		})
		if err != nil {
			if isUniqueViolation(err) {
				return ErrDuplicatePath
			}
			return fmt.Errorf("insert path: %w", err)
		}
		if err := writePathHops(ctx, q, act, out.ID, in.DeviceIDs, in.CreateMissingLinks, origin); err != nil {
			return err
		}
		if err := queue.Reprioritize(ctx, q); err != nil {
			return fmt.Errorf("reprioritize queue: %w", err)
		}
		return audit.Log(ctx, q, act, "caminho_criado", out.Name, map[string]any{
			"id": out.ID, "kind": out.Kind, "hops": len(in.DeviceIDs),
		})
	})
	return out, err
}

// UpdatePath updates a path's metadata and optionally replaces its hops.
func (s *Service) UpdatePath(ctx context.Context, act audit.Actor, id int64, patch PathPatch) (store.Path, error) {
	if patch.Name != nil && strings.TrimSpace(*patch.Name) == "" {
		return store.Path{}, ErrMissingName
	}
	if patch.Kind != nil && !ValidPathKind(strings.TrimSpace(*patch.Kind)) {
		return store.Path{}, ErrInvalidPathKind
	}
	origin := strings.TrimSpace(patch.Origin)
	if origin == "" {
		origin = "usuario"
	}
	if !ValidLinkOrigin(origin) {
		return store.Path{}, ErrInvalidLinkOrigin
	}
	if patch.DeviceIDs != nil {
		if err := validatePathDevices(patch.DeviceIDs); err != nil {
			return store.Path{}, err
		}
	}

	var out store.Path
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cur, err := q.GetPath(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPathNotFound
		}
		if err != nil {
			return fmt.Errorf("get path: %w", err)
		}

		name := cur.Name
		if patch.Name != nil {
			name = strings.TrimSpace(*patch.Name)
		}
		kind := cur.Kind
		pos := cur.Position
		if patch.Kind != nil && strings.TrimSpace(*patch.Kind) != cur.Kind {
			kind = strings.TrimSpace(*patch.Kind)
			pos, err = q.NextPathPosition(ctx, kind)
			if err != nil {
				return fmt.Errorf("next path position: %w", err)
			}
		}
		note := cur.Note
		if patch.Note != nil {
			note = strings.TrimSpace(*patch.Note)
		}

		if patch.DeviceIDs != nil {
			if err := CheckDevices(ctx, q, patch.DeviceIDs); err != nil {
				return err
			}
		}

		out, err = q.UpdatePath(ctx, store.UpdatePathParams{
			ID:       cur.ID,
			Name:     name,
			Kind:     kind,
			Position: pos,
			Note:     note,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return ErrDuplicatePath
			}
			return fmt.Errorf("update path: %w", err)
		}
		if patch.DeviceIDs != nil {
			if err := q.DeletePathHops(ctx, out.ID); err != nil {
				return fmt.Errorf("delete path hops: %w", err)
			}
			if err := writePathHops(ctx, q, act, out.ID, patch.DeviceIDs, patch.CreateMissingLinks, origin); err != nil {
				return err
			}
		}
		if err := queue.Reprioritize(ctx, q); err != nil {
			return fmt.Errorf("reprioritize queue: %w", err)
		}
		return audit.Log(ctx, q, act, "caminho_atualizado", out.Name, map[string]any{
			"id": out.ID, "kind": out.Kind,
		})
	})
	return out, err
}

// DeletePath removes a path and updates the reading queue priority.
func (s *Service) DeletePath(ctx context.Context, act audit.Actor, id int64) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cur, err := q.GetPath(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPathNotFound
		}
		if err != nil {
			return fmt.Errorf("get path: %w", err)
		}
		if _, err := q.DeletePath(ctx, id); err != nil {
			return fmt.Errorf("delete path: %w", err)
		}
		if err := queue.Reprioritize(ctx, q); err != nil {
			return fmt.Errorf("reprioritize queue: %w", err)
		}
		return audit.Log(ctx, q, act, "caminho_removido", cur.Name, map[string]any{"id": id})
	})
}

// ReorderPaths updates the priority order of paths per kind.
func (s *Service) ReorderPaths(ctx context.Context, act audit.Actor, ids []int64) error {
	if len(ids) == 0 {
		return ErrInvalidOrder
	}
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return ErrInvalidOrder
		}
		if _, ok := seen[id]; ok {
			return ErrInvalidOrder
		}
		seen[id] = struct{}{}
	}

	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		all, err := q.ListPaths(ctx)
		if err != nil {
			return fmt.Errorf("list paths: %w", err)
		}
		byID := make(map[int64]store.Path, len(all))
		for _, p := range all {
			byID[p.ID] = p
		}
		for _, id := range ids {
			if _, ok := byID[id]; !ok {
				return ErrPathNotFound
			}
		}

		// Reorder each kind independently, placing listed IDs first in their requested order.
		nextPos := map[string]int32{}
		for _, id := range ids {
			k := byID[id].Kind
			if err := q.UpdatePathPosition(ctx, store.UpdatePathPositionParams{ID: id, Position: nextPos[k]}); err != nil {
				return fmt.Errorf("update path position: %w", err)
			}
			nextPos[k]++
		}
		for _, p := range all {
			if _, listed := seen[p.ID]; listed {
				continue
			}
			if err := q.UpdatePathPosition(ctx, store.UpdatePathPositionParams{ID: p.ID, Position: nextPos[p.Kind]}); err != nil {
				return fmt.Errorf("update path position: %w", err)
			}
			nextPos[p.Kind]++
		}
		if err := queue.Reprioritize(ctx, q); err != nil {
			return fmt.Errorf("reprioritize queue: %w", err)
		}
		return audit.Log(ctx, q, act, "caminhos_reordenados", "", map[string]any{"ids": ids})
	})
}
