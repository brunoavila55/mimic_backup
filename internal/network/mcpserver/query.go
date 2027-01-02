//nolint:misspell // Portuguese tool fields and messages.
package mcpserver

import (
	"context"
	"strings"
	"time"

	"mimic/internal/network/audit"
)

type queryInput struct {
	device
	Case     int64    `json:"caso_id,omitempty" jsonschema:"Caso aberto com abrir_caso. Registra nele o que foi consultado"`
	Commands []string `json:"comandos" jsonschema:"De 1 a 5 comandos de consulta do RouterOS, um por item, como /ip route print where dst-address=0.0.0.0/0"`
}

// query runs commands written by the AI. Only reading passes, and every attempt is in the history.
func (s *server) query(ctx context.Context, c call, in queryInput) (any, error) {
	if len(in.Commands) == 0 || len(in.Commands) > maxKinds {
		return nil, advice("Envie de 1 a 5 comandos.")
	}
	id, node, err := s.visit(ctx, in.device, in.Case)
	if err != nil {
		return nil, err
	}
	if !node.LiveQuery {
		return nil, advice("A consulta livre está desligada neste equipamento. Uma pessoa pode ligar na ficha dele, na aba IA. Enquanto isso, use diagnosticar_equipamento.")
	}
	// Masked also when accepted: a filter may have a password that only a rule of the team knows.
	record := func(action string, commands []string) error {
		target := strings.ToValidUTF8(strings.ReplaceAll(truncate(strings.Join(commands, " | "), 1000), "\x00", ""), "?")
		target, err := s.reader.Hide(ctx, target)
		if err != nil {
			return err
		}
		return audit.Log(ctx, s.q, audit.Actor{TokenID: c.ID}, action, node.Name+": "+target, object{"dispositivo_id": id})
	}
	commands, err := s.reader.Check(ctx, node.ID, in.Commands)
	if err != nil {
		if failed := record("mcp.comando_recusado", in.Commands); failed != nil {
			return nil, failed
		}
		return nil, shown(err)
	}
	if !s.busy.enter(node.ID) {
		return nil, errBusy
	}
	defer s.busy.leave(node.ID)
	if err := record("mcp.comando_executado", commands); err != nil {
		return nil, err
	}
	answers, err := s.reader.Query(ctx, node.ID, commands)
	if err != nil {
		return nil, shown(err)
	}
	checks, err := s.recordChecks(ctx, c, in.Case, id, answers, func(command string) (string, string) { return "comando", command })
	if err != nil {
		return nil, err
	}
	return object{"dispositivo_id": id, "consultado_em": time.Now(), "respostas": replies(answers, checks)}, nil
}
