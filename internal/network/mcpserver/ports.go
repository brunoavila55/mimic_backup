package mcpserver

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/ipam"
	"mimic/internal/network/store"
)

const maxPorts = 60

type portsInput struct {
	device
	Text string `json:"texto,omitempty" jsonschema:"Parte do nome da porta, do comentário ou do IP"`
}

type portView struct {
	DeviceID  int64    `json:"dispositivo_id"`
	Name      string   `json:"porta"`
	Comment   string   `json:"comentario,omitempty"`
	Addresses []string `json:"ips,omitempty"`
}

// ports reads the released files, but only the names, comments and addresses of the ports leave.
func (s *server) ports(ctx context.Context, _ call, in portsInput) (any, error) {
	id, err := s.resolve(ctx, in.device, true)
	if err != nil {
		return nil, err
	}
	text := strings.ToLower(strings.TrimSpace(in.Text))
	if id == 0 && text == "" {
		return nil, advice("Informe o equipamento ou um texto para procurar.")
	}
	list, total, read := []portView{}, 0, 0
	for next := int64(0); ; {
		b, err := s.q.MCPSearchNext(ctx, store.MCPSearchNextParams{Device: id, FirstID: next})
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return nil, err
		}
		next = b.DeviceID + 1
		read++
		for _, p := range ipam.Parse(b.MaskedText).Ports {
			v := portView{DeviceID: b.DeviceID, Name: p.Name, Comment: truncate(p.Comment, 200)}
			for _, a := range p.Addresses {
				v.Addresses = append(v.Addresses, a.Prefix.String())
				if v.Comment == "" {
					v.Comment = truncate(a.Comment, 200)
				}
			}
			if text != "" && !strings.Contains(strings.ToLower(v.Name+"\n"+v.Comment+"\n"+strings.Join(v.Addresses, "\n")), text) {
				continue
			}
			if total++; len(list) < maxPorts {
				list = append(list, v)
			}
		}
	}
	if read == 0 {
		return nil, advice("Nenhum backup liberado para consultar.")
	}
	return object{"portas": list, "total": total}, nil
}
