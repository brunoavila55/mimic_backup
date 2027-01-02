// Package mcpserver exposes the masked, released network data over Streamable HTTP.
package mcpserver

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mimic/internal/network/audit"
	"mimic/internal/network/auth"
	"mimic/internal/network/findings"
	"mimic/internal/network/inventory"
	"mimic/internal/network/metrics"
	"mimic/internal/network/queue"
	"mimic/internal/network/store"
	"mimic/internal/network/topology"
)

type server struct {
	db       *pgxpool.Pool
	q        *store.Queries
	topology *topology.Service
	sdk      *mcp.Server
	writes   map[string]bool
	key      [32]byte
	reader   Reader
	charts   metrics.Charts
	busy     busy
}
type tokenKey struct{}
type token = store.UseMCPTokenRow
type object = map[string]any
type advice string

func (e advice) Error() string { return string(e) }

const maxBody = 1 << 20

// New builds a stateless endpoint. Reading state lives in PostgreSQL, never in
// transport sessions. Each request receives a freshly authenticated identity.
func New(db *pgxpool.Pool, service *auth.Service, baseURL string, reader Reader, zabbix metrics.Zabbix) http.Handler {
	s := newServer(db)
	s.reader, s.charts = reader, metrics.Charts{Q: s.q, Zabbix: zabbix}
	s.topology, s.writes = topology.New(db), map[string]bool{}
	quiet := slog.New(slog.DiscardHandler)
	s.sdk = mcp.NewServer(&mcp.Implementation{Name: "mimic", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: instructions, Logger: quiet, Capabilities: &mcp.ServerCapabilities{},
	})
	s.register()
	s.prompts()
	s.sdk.AddReceivingMiddleware(s.audit)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.sdk }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, Logger: quiet, MaxRequestBodyBytes: maxBody, PropagateRequestCancellation: true,
	})
	u, _ := url.Parse(baseURL)
	var limit limiter
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if origins := r.Header.Values("Origin"); len(origins) > 0 && (len(origins) != 1 || u == nil || !strings.EqualFold(origins[0], u.Scheme+"://"+u.Host)) {
			http.Error(w, "Origem inválida. Confira o endereço do aplicativo.", http.StatusForbidden)
			return
		}
		scheme, value, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || len(r.Header.Values("Authorization")) != 1 {
			value = ""
		}
		t, err := service.MCPToken(r.Context(), value)
		if err != nil {
			// Points web clients (claude.ai, ChatGPT) to the login flow.
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+strings.TrimSuffix(baseURL, "/")+`/.well-known/oauth-protected-resource/mcp"`)
			http.Error(w, "Conecte de novo pela tela Conectar, ou use um token Bearer válido criado nela.", http.StatusUnauthorized)
			return
		}
		if !limit.allow(t.ID) {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "Muitas chamadas. Aguarde um minuto.", http.StatusTooManyRequests)
			return
		}
		if r.ContentLength > maxBody {
			http.Error(w, "Reduza o pedido a 1 MB.", http.StatusRequestEntityTooLarge)
			return
		}
		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tokenKey{}, t)))
	})
}

type limiter struct {
	mu     sync.Mutex
	until  time.Time
	counts map[int64]int
}

func (l *limiter) allow(id int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Now().After(l.until) {
		l.until = time.Now().Add(time.Minute)
		l.counts = map[int64]int{}
	}
	l.counts[id]++
	return l.counts[id] <= 240
}

// Only log known method/tool names and strictly numeric input IDs. In particular,
// neither arbitrary RPC names nor SDK validation errors are safe to persist.
func (s *server) audit(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		t, ok := ctx.Value(tokenKey{}).(token)
		if !ok {
			return nil, auth.ErrInvalidToken
		}
		action := "protocolo"
		ids := object{}
		write := false
		switch p := req.GetParams().(type) {
		case *mcp.CallToolParamsRaw:
			if _, known := s.writes[p.Name]; known {
				action = p.Name
				write = s.writes[p.Name]
			}
			ids = numericIDs(p.Arguments)
		case *mcp.GetPromptParams:
			if p.Name == "ler_fila" || p.Name == "analisar_rede" || p.Name == "investigar_problema" {
				action = p.Name
			}
		default:
			switch method {
			case "initialize", "notifications/initialized", "tools/list", "prompts/list", "ping":
				action = method
			}
		}
		if err := audit.Log(ctx, s.q, audit.Actor{TokenID: t.ID}, "mcp."+action, "", ids); err != nil {
			return nil, advice("Não foi possível registrar a chamada. Tente novamente.")
		}
		if write && t.Scope != "read_write" {
			return failure("Use um token read_write para gravar alterações."), nil
		}
		res, err := next(ctx, method, req)
		if method == "tools/call" {
			if err != nil {
				return failure("Confira o nome da ferramenta e os campos obrigatórios."), nil
			}
			if result, ok := res.(*mcp.CallToolResult); ok && result.IsError && result.StructuredContent == nil {
				return failure("Confira os campos, seus tipos e os valores obrigatórios na descrição da ferramenta."), nil
			}
		}
		return res, err
	}
}

// numericIDs keeps from the arguments only what is safe to store.
func numericIDs(raw json.RawMessage) object {
	ids := object{}
	var args map[string]json.RawMessage
	if json.Unmarshal(raw, &args) == nil {
		for _, k := range []string{"backup_id", "dispositivo_id", "analise_id", "ligacao_id", "dispositivo_a_id", "dispositivo_b_id", "caminho_id", "base_backup_id", "caso_id"} {
			var id int64
			if json.Unmarshal(args[k], &id) == nil && id > 0 {
				ids[k] = id
			}
		}
	}
	return ids
}

func newServer(db *pgxpool.Pool) *server {
	s := &server{db: db, q: store.New(db)}
	rand.Read(s.key[:])
	return s
}

func failure(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}, StructuredContent: object{"erro": msg}}
}

func safeError(err error) string {
	var msg advice
	var validation findings.ValidationError
	switch {
	case errors.As(err, &msg), errors.As(err, &validation), errors.Is(err, queue.ErrReservation), errors.Is(err, inventory.ErrBatch):
		return err.Error()
	case errors.Is(err, pgx.ErrNoRows):
		return "Registro indisponível. Confira os IDs e a liberação do backup."
	case errors.Is(err, context.DeadlineExceeded):
		return "Tempo esgotado. Reduza a faixa ou filtre por equipamento."
	}
	for _, known := range []error{topology.ErrSameDevice, topology.ErrDuplicateLink, topology.ErrLinkConfirmed, topology.ErrDuplicatePath, topology.ErrPathTooShort, topology.ErrDeviceNotFound} {
		if errors.Is(err, known) {
			return known.Error() + ". Confira os dados no mapa."
		}
	}
	return internalFailure
}

const internalFailure = "Não foi possível concluir. Confira os campos e tente novamente."

// logFailure records an unexpected error without its text, which could quote
// configuration or arguments.
func logFailure(ctx context.Context, tool string, err error) {
	attrs := []any{"tool", tool, "type", fmt.Sprintf("%T", err)}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		attrs = append(attrs, "sqlstate", pg.Code, "constraint", pg.ConstraintName)
	}
	slog.ErrorContext(ctx, "mcp tool failed", attrs...)
}

type call struct {
	token
	cursorKey []byte
}

func add[T any](s *server, name, description string, write bool, fn func(context.Context, call, T) (any, error)) {
	s.writes[name] = write
	if write {
		description += " Exige token read_write."
	}
	mcp.AddTool(s.sdk, &mcp.Tool{Name: name, Description: description}, func(ctx context.Context, req *mcp.CallToolRequest, in T) (*mcp.CallToolResult, any, error) {
		t, _ := ctx.Value(tokenKey{}).(token)
		c := call{t, s.cursorKey(t.ID, name, req.Params.Arguments)}
		out, err := fn(ctx, c, in)
		if err != nil {
			msg := safeError(err)
			if msg == internalFailure {
				logFailure(ctx, name, err)
			}
			return failure(msg), nil, nil
		}
		raw, err := json.Marshal(out)
		if err != nil || len(raw) > maxReply {
			return failure("Resposta muito grande. Reduza a faixa ou filtre por equipamento."), nil, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, nil, nil
	})
}
