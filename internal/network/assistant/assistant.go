// Package assistant is the chat inside Mimic. It asks the LLM of the settings, the same one of the address plan,
// and lets it query names, ports, comments and addresses, never a configuration. It is independent of the MCP,
// where each person connects an AI app.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/audit"
	"mimic/internal/network/llm"
	"mimic/internal/network/mcpserver"
	"mimic/internal/network/redact"
	"mimic/internal/network/store"
)

const (
	maxRounds   = 12    // calls to the model for one question
	maxResult   = 20000 // bytes of one query, because small models have a small context
	maxHistory  = 20
	maxChars    = 60000 // the whole conversation
	hourlyLimit = 40    // questions of one person
	timeLimit   = 5 * time.Minute
	showBackup  = "mostrar_backup"
)

// Problem is a message ready to show.
type Problem string

func (p Problem) Error() string { return string(p) }

// The problems the callers tell apart.
const (
	ErrNotConfigured = Problem("O chat precisa de uma LLM. Peça a um administrador para configurar em Configurações, LLM.")
	ErrLimit         = Problem("Você chegou ao limite de perguntas por hora. Tente de novo mais tarde.")
	ErrConversation  = Problem("Não foi possível ler a conversa. Comece uma nova.")
	errEmpty         = Problem("A LLM não respondeu. Pergunte de outro jeito ou use um modelo maior.")
)

// Message is one side of the conversation. Only its text is kept, by the browser.
type Message struct {
	Role string `json:"role"` // user or assistant
	Text string `json:"text"`
}

// Event is one piece of the answer, in the order it happens.
type Event struct {
	Type   string  `json:"type"` // text, step, backup, error, done or wait
	Text   string  `json:"text,omitempty"`
	Backup *Backup `json:"backup,omitempty"`
}

// Backup identifies what the screen offers to open. The person gets it with their own session.
type Backup struct {
	DeviceID int64  `json:"device_id"`
	BackupID int64  `json:"backup_id"`
	Name     string `json:"name"`
}

// Source returns the LLM chosen by the administrator, or nil.
type Source func(context.Context) (*llm.Settings, error)

// Service answers questions.
type Service struct {
	q      *store.Queries
	tools  *mcpserver.Toolbox
	source Source
	redact *redact.Engine
	log    *slog.Logger
	stop   context.Context //nolint:containedctx // ends the answers with the server
	halt   context.CancelFunc

	mu    sync.Mutex
	asked map[int64][]time.Time
}

// New creates the service.
func New(db *pgxpool.Pool, redactionKey []byte, log *slog.Logger, source Source) *Service {
	s := &Service{q: store.New(db), tools: mcpserver.NewToolbox(db), source: source, redact: redact.New(redactionKey), log: log, asked: map[int64][]time.Time{}}
	s.stop, s.halt = context.WithCancel(context.Background())
	return s
}

// Close interrupts the answers in progress.
func (s *Service) Close() { s.halt() }

func (s *Service) allow(userID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	hourAgo := time.Now().Add(-time.Hour)
	recent := slices.DeleteFunc(s.asked[userID], func(t time.Time) bool { return t.Before(hourAgo) })
	if len(recent) >= hourlyLimit {
		s.asked[userID] = recent
		return false
	}
	s.asked[userID] = append(recent, time.Now())
	return true
}

// conversation checks what the browser sent and prepares it for the model.
func (s *Service) conversation(history []Message) ([]llm.Message, error) {
	if len(history) == 0 || len(history) > maxHistory || len(history)%2 == 0 {
		return nil, ErrConversation
	}
	size := 0
	out := make([]llm.Message, 0, len(history)+1)
	out = append(out, llm.Message{Role: "system", Content: instructions})
	for i, m := range history {
		text := strings.TrimSpace(m.Text)
		size += len(text)
		if text == "" || size > maxChars {
			return nil, ErrConversation
		}
		switch {
		case i%2 == 0 && m.Role == "user":
			// A pasted configuration may bring passwords. A single line is a question, where "a senha do POP" is not a secret.
			if lines := strings.Split(text, "\n"); len(lines) > 1 {
				text = strings.Join(s.redact.Apply(lines, nil).Lines, "\n")
			}
			out = append(out, llm.Message{Role: "user", Content: text})
		case i%2 == 1 && m.Role == "assistant":
			out = append(out, llm.Message{Role: "assistant", Content: text})
		default:
			return nil, ErrConversation
		}
	}
	return out, nil
}

func (s *Service) offered() []llm.Tool {
	var out []llm.Tool
	for _, t := range s.tools.Tools {
		out = append(out, llm.Tool{Name: t.Name, Description: t.Description, Parameters: t.Schema})
	}
	return append(out, llm.Tool{Name: showBackup, Description: "Mostra na tela os botões para a pessoa abrir ou baixar o backup atual de um equipamento. Use quando pedirem o backup ou a configuração inteira.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"dispositivo_id": map[string]any{"type": "integer"}}, "required": []string{"dispositivo_id"}}})
}

// steps are what the screen shows while the model works.
var steps = map[string]string{
	"listar_dispositivos": "Procurando o equipamento", "resumo_dispositivo": "Consultando o equipamento",
	"consultar_portas": "Consultando as portas", "listar_caminhos": "Vendo os caminhos", "mapear_vizinhanca": "Vendo as ligações",
	"enderecos_livres": "Procurando endereços livres", showBackup: "Separando o backup",
}

// Ask answers the last message of the conversation. emit receives the pieces and is never called at the same
// time twice. The error is a Problem when it can be shown.
func (s *Service) Ask(ctx context.Context, userID int64, history []Message, emit func(Event)) error {
	messages, err := s.conversation(history)
	if err != nil {
		return err
	}
	model, err := s.source(ctx)
	if err != nil {
		s.log.Error("chat: LLM settings", "error", err)
		return Problem("Não foi possível abrir a configuração da LLM. Salve a chave de novo em Configurações, LLM.")
	}
	if model == nil {
		return ErrNotConfigured
	}
	if !s.allow(userID) {
		return ErrLimit
	}
	if err := audit.Log(ctx, s.q, audit.Actor{UserID: userID}, "chat_pergunta", "", map[string]any{"modelo": model.Model}); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeLimit)
	defer cancel()
	defer context.AfterFunc(s.stop, cancel)()

	tools := s.offered()
	wrote := false
	for range maxRounds {
		first := true
		reply, err := llm.Converse(ctx, *model, messages, tools, func(text string) {
			if first && wrote {
				text = "\n\n" + text // the text of each round is another paragraph
			}
			first, wrote = false, true
			emit(Event{Type: "text", Text: text})
		})
		if err != nil {
			return s.explain(err)
		}
		if reply.Truncated {
			return Problem("A resposta ficou grande demais e parou aqui. Peça uma parte por vez.")
		}
		if len(reply.ToolCalls) == 0 {
			if reply.Text == "" {
				return errEmpty
			}
			return nil
		}
		messages = append(messages, llm.Message{Role: "assistant", Content: reply.Text, ToolCalls: reply.ToolCalls})
		for _, c := range reply.ToolCalls {
			text := s.use(ctx, userID, c.Function.Name, json.RawMessage(c.Function.Arguments), emit)
			if len(text) > maxResult {
				text = "Resposta muito grande. Filtre por equipamento ou por texto."
			}
			messages = append(messages, llm.Message{Role: "tool", ToolCallID: c.ID, Content: text})
		}
		if ctx.Err() != nil {
			return s.explain(ctx.Err())
		}
	}
	return Problem("A pergunta exigiu consultas demais. Cite o equipamento ou o local para ir direto ao ponto.")
}

// explain turns a failure of the LLM into something to do. The log gets no text of the conversation.
func (s *Service) explain(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return Problem("A resposta demorou demais. Faça uma pergunta mais específica.")
	}
	if e, ok := errors.AsType[*llm.Error](err); ok {
		s.log.Error("chat: LLM", "problem", e.Message)
		return Problem(e.Message)
	}
	return err
}

func (s *Service) use(ctx context.Context, userID int64, name string, args json.RawMessage, emit func(Event)) string {
	if label := steps[name]; label != "" {
		emit(Event{Type: "step", Text: label})
	}
	if name != showBackup {
		text, _ := s.tools.Call(ctx, userID, name, args)
		return text
	}
	// The model gets only the confirmation. The file goes from the server to the person, with their own login.
	text, failed := s.tools.Call(ctx, userID, "resumo_dispositivo", args)
	if failed {
		return text
	}
	var device struct {
		ID     int64  `json:"dispositivo_id"`
		Name   string `json:"nome"`
		Backup *int64 `json:"backup_id"`
		Status string `json:"situacao"`
	}
	if err := json.Unmarshal([]byte(text), &device); err != nil {
		return "Não foi possível abrir o equipamento."
	}
	if device.Backup == nil {
		return "Este equipamento não tem backup liberado. Situação: " + device.Status + "."
	}
	emit(Event{Type: "backup", Backup: &Backup{DeviceID: device.ID, BackupID: *device.Backup, Name: device.Name}})
	return "Os botões do backup de " + device.Name + " já estão na tela."
}

// Configured says whether there is an LLM to answer.
func (s *Service) Configured(ctx context.Context) (bool, error) {
	model, err := s.source(ctx)
	return model != nil, err
}
