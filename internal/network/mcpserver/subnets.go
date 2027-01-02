//nolint:misspell // Portuguese tool fields and messages.
package mcpserver

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/audit"
	"mimic/internal/network/ipam"
	"mimic/internal/network/store"
)

type subnetInput struct {
	Prefix string `json:"rede" jsonschema:"Sub-rede com o tamanho, como 192.0.2.0/30"`
	Name   string `json:"nome" jsonschema:"Até 80 caracteres, como Enlace core e borda"`
}

// nameSubnet records a suggestion. The subnet must be on a port of a released file, so an invented
// one is refused.
func (s *server) nameSubnet(ctx context.Context, c call, in subnetInput) (any, error) {
	prefix, err := ipam.ParseNetwork(in.Prefix)
	if err != nil {
		return nil, advice("Escreva a rede com o tamanho, como 192.0.2.0/24.")
	}
	name := ipam.Short(in.Name, 80)
	if name == "" {
		return nil, advice("Escreva um nome para a rede.")
	}
	used, err := s.subnetInUse(ctx, prefix)
	if err != nil {
		return nil, err
	}
	if !used {
		return nil, advice("Nenhuma porta dos backups liberados usa esta rede. Confira com consultar_portas.")
	}
	var saved int64
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if saved, err = q.IpamSuggestLabel(ctx, store.IpamSuggestLabelParams{Prefix: prefix, Name: name}); err != nil || saved == 0 {
			return err
		}
		return audit.Log(ctx, q, audit.Actor{TokenID: c.ID}, "ipam_nome_sugerido", prefix.String(), nil)
	})
	if err != nil {
		return nil, err
	}
	if saved == 0 {
		return object{"gravado": false, "motivo": "Uma pessoa já deu nome a esta rede."}, nil
	}
	return object{"gravado": true}, nil
}

func (s *server) subnetInUse(ctx context.Context, prefix netip.Prefix) (bool, error) {
	for next := int64(0); ; {
		b, err := s.q.MCPSearchNext(ctx, store.MCPSearchNextParams{FirstID: next})
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		next = b.DeviceID + 1
		if !strings.Contains(b.MaskedText, ".") && !strings.Contains(b.MaskedText, ":") {
			continue
		}
		for _, p := range ipam.Parse(b.MaskedText).Ports {
			if slices.ContainsFunc(p.Addresses, func(a ipam.Address) bool { return a.Prefix.Masked() == prefix }) {
				return true, nil
			}
		}
	}
}
