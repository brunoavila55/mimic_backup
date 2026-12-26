package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/audit"
)

// Tool is one query the chat inside Mimic can make.
type Tool struct {
	Name, Description string
	Schema            *jsonschema.Schema

	schema *jsonschema.Resolved
	run    func(context.Context, call, json.RawMessage) (any, error)
}

// Toolbox gives the chat inside Mimic the same masked and released data that this package protects.
// It is not part of the MCP: no token, no connection, and it can only read.
type Toolbox struct {
	s      *server
	Tools  []*Tool
	byName map[string]*Tool
}

func offer[T any](b *Toolbox, name, description string, fn func(context.Context, call, T) (any, error)) {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic(fmt.Sprintf("schema of %s: %v", name, err)) // a mistake in the code, seen by any test
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		panic(fmt.Sprintf("schema of %s: %v", name, err))
	}
	t := &Tool{Name: name, Description: description, Schema: schema, schema: resolved, run: func(ctx context.Context, c call, raw json.RawMessage) (any, error) {
		var in T
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, wrongFields
		}
		return fn(ctx, c, in)
	}}
	b.Tools = append(b.Tools, t)
	b.byName[name] = t
}

const wrongFields = advice("Confira os campos, seus tipos e os valores obrigatórios na descrição da ferramenta.")

// NewToolbox lists the queries of the chat.
//
//nolint:misspell // Portuguese tool names and descriptions.
func NewToolbox(db *pgxpool.Pool) *Toolbox {
	s := newServer(db)
	b := &Toolbox{s: s, byName: map[string]*Tool{}}
	offer(b, "listar_dispositivos", "Lista os equipamentos por local, marca, função, caminho ou situação. Use sem filtro quando um nome não for encontrado: a pessoa pode ter escrito sem acento, abreviado ou citado o local.", s.devices)
	offer(b, "resumo_dispositivo", "Modelo, versão, backup_id atual, totais do inventário e achados abertos de um equipamento, pelo ID ou por parte do nome.", s.summary)
	offer(b, "ler_configuracao", "Lê uma faixa numerada da configuração, com as senhas mascaradas. Para continuar, repita os parâmetros com o cursor. Prefira buscar_configuracao para achar o trecho antes. Não use leitura_id.", s.read)
	offer(b, "buscar_configuracao", "Busca texto literal ou expressão RE2 nas configurações atuais, de um equipamento ou de todos. Até 50 resultados por página.", s.search)
	offer(b, "comparar_backups", "Compara duas versões da configuração do mesmo equipamento.", s.compare)
	offer(b, "consultar_inventario", "Interfaces, VLANs, endereços e outros itens já registrados, por equipamento ou tipo. Pode estar incompleto: vazio não prova ausência.", s.inventory)
	offer(b, "listar_caminhos", "Caminhos principais e de reserva, com os equipamentos na ordem.", s.paths)
	offer(b, "mapear_vizinhanca", "Ligações confirmadas e sugeridas entre equipamentos, com as interfaces.", s.links)
	offer(b, "listar_achados", "Problemas já registrados na rede, por equipamento ou situação.", s.findings)
	offer(b, "enderecos_livres", "Calcula sub-redes IPv4 que não aparecem em nenhuma configuração lida. Sem bloco, mostra os blocos onde já há ligações ponto a ponto, primeiro os do equipamento informado. Com bloco, devolve as sub-redes livres dentro dele. Use sempre esta ferramenta para sugerir IP, nunca deduza de cabeça.", s.freeAddresses)
	return b
}

// Call runs one query for a person and records it. The text is ready for the model. failed says the
// query did not work, and then the text explains what to change.
func (b *Toolbox) Call(ctx context.Context, userID int64, name string, args json.RawMessage) (text string, failed bool) {
	t := b.byName[name]
	if t == nil {
		return "Esta ferramenta não existe.", true
	}
	if len(bytes.TrimSpace(args)) == 0 {
		args = json.RawMessage("{}")
	}
	var fields any
	if json.Unmarshal(args, &fields) != nil || t.schema.Validate(fields) != nil {
		return string(wrongFields), true
	}
	if err := audit.Log(ctx, b.s.q, audit.Actor{UserID: userID}, "chat."+name, "", numericIDs(args)); err != nil {
		logFailure(ctx, name, err)
		return "Não foi possível registrar a consulta. Tente novamente.", true
	}
	// The scope refuses reservations, and the negative number keeps cursors apart from those of the tokens.
	c := call{token{ID: -userID, Scope: "read"}, b.s.cursorKey(-userID, name, args)}
	out, err := t.run(ctx, c, args)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return "Consulta interrompida.", true
		}
		msg := safeError(err)
		if msg == internalFailure {
			logFailure(ctx, name, err)
		}
		return msg, true
	}
	raw, err := json.Marshal(out)
	if err != nil || len(raw) > maxReply {
		return "Resposta muito grande. Reduza a faixa ou filtre por equipamento.", true
	}
	return string(raw), false
}
