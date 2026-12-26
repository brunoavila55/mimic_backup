// Package assistant is the chat inside Mimic. The server calls the model with its own API key and lets it
// query the backups, already masked. It is independent of the MCP, where each person connects an AI app.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/audit"
	"mimic/internal/network/mcpserver"
	"mimic/internal/network/redact"
	"mimic/internal/network/store"
	"mimic/pkg/crypto"
)

const (
	// DefaultModel is used until someone chooses another one.
	DefaultModel = "claude-opus-5-6"
	haiku        = "claude-haiku-5-5"

	maxRounds   = 24 // calls to the model for one question
	maxTokens   = 16000
	maxHistory  = 20
	maxChars    = 60000 // the whole conversation
	hourlyLimit = 40    // questions of one person
	timeLimit   = 5 * time.Minute
	showBackup  = "mostrar_backup"
)

// Model is an option of the settings screen.
type Model struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Models are the ones the chat was written for.
var Models = []Model{
	{DefaultModel, "Claude Opus 5.6, respostas melhores"},
	{"claude-sonnet-5-6", "Claude Sonnet 5.6, mais barato"},
	{haiku, "Claude Haiku 5.5, o mais barato e rápido"},
}

// Problem is a message ready to show.
type Problem string

func (p Problem) Error() string { return string(p) }

// The problems the callers tell apart.
const (
	ErrNotConfigured = Problem("O chat ainda não foi configurado. Peça a um administrador para cadastrar a chave em Configurações, Chat com IA.")
	ErrLimit         = Problem("Você chegou ao limite de perguntas por hora. Tente de novo mais tarde.")
	ErrKey           = Problem("O provedor da IA não aceitou a chave. Confira a chave em Configurações, Chat com IA.")
	ErrConversation  = Problem("Não foi possível ler a conversa. Comece uma nova.")
	errGeneric       = Problem("A IA não conseguiu responder. Tente de novo em instantes.")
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

// Service answers questions.
type Service struct {
	db     *pgxpool.Pool
	q      *store.Queries
	tools  *mcpserver.Toolbox
	redact *redact.Engine
	log    *slog.Logger
	opts   []option.RequestOption
	stop   context.Context
	halt   context.CancelFunc

	mu    sync.Mutex
	asked map[int64][]time.Time
}

// New creates the service. opts exist for the tests.
func New(db *pgxpool.Pool, redactionKey []byte, log *slog.Logger, opts ...option.RequestOption) *Service {
	s := &Service{db: db, q: store.New(db), tools: mcpserver.NewToolbox(db), redact: redact.New(redactionKey), log: log, opts: opts, asked: map[int64][]time.Time{}}
	s.stop, s.halt = context.WithCancel(context.Background())
	return s
}

// Close interrupts the answers in progress.
func (s *Service) Close() { s.halt() }

/* ---------- settings ---------- */

// Settings never include the key.
type Settings struct {
	Configured bool       `json:"configured"`
	Model      string     `json:"model"`
	Models     []Model    `json:"models"`
	UpdatedAt  *time.Time `json:"updated_at"`
	UpdatedBy  string     `json:"updated_by"`
}

// Settings returns what the screens show.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	out := Settings{Model: DefaultModel, Models: Models}
	row, err := s.q.AssistantSettings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Configured, out.Model, out.UpdatedAt, out.UpdatedBy = true, row.Model, &row.UpdatedAt, row.UpdatedByName
	return out, nil
}

// Save checks the key with the provider, without cost, before storing it encrypted. An empty key keeps the current one.
func (s *Service) Save(ctx context.Context, userID int64, key, model string) error {
	if !slices.ContainsFunc(Models, func(m Model) bool { return m.ID == model }) {
		return Problem("Escolha um dos modelos da lista.")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		current, _, err := s.credentials(ctx)
		if errors.Is(err, ErrNotConfigured) {
			return Problem("Cole a chave da API.")
		}
		if err != nil {
			return err
		}
		key = current
	}
	client := s.client(key)
	if _, err := client.Models.Get(ctx, model, anthropic.ModelGetParams{}); err != nil {
		return s.explain(err)
	}
	encrypted, err := crypto.Encrypt(key)
	if err != nil {
		return fmt.Errorf("encrypt key: %w", err)
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.SaveAssistantSettings(ctx, store.SaveAssistantSettingsParams{ApiKeyEncrypted: encrypted, Model: model, UpdatedBy: userID}); err != nil {
			return err
		}
		return audit.Log(ctx, q, audit.Actor{UserID: userID}, "chat_configurado", "", map[string]any{"modelo": model})
	})
}

// Remove deletes the key, which turns the chat off.
func (s *Service) Remove(ctx context.Context, userID int64) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := store.New(tx)
		n, err := q.DeleteAssistantSettings(ctx)
		if err != nil || n == 0 {
			return err
		}
		return audit.Log(ctx, q, audit.Actor{UserID: userID}, "chat_desligado", "", nil)
	})
}

func (s *Service) credentials(ctx context.Context) (key, model string, err error) {
	row, err := s.q.AssistantSettings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotConfigured
	}
	if err != nil {
		return "", "", err
	}
	key, err = crypto.Decrypt(row.ApiKeyEncrypted)
	if err != nil {
		return "", "", Problem("A chave guardada não abre mais, porque a SECRET_KEY do Mimic mudou. Cadastre a chave de novo.")
	}
	return key, row.Model, nil
}

// client ignores the environment, so only the key saved in the settings is ever used.
func (s *Service) client(key string) anthropic.Client {
	return anthropic.NewClient(append([]option.RequestOption{option.WithoutEnvironmentDefaults(), option.WithAPIKey(key)}, s.opts...)...)
}

// explain turns a failure of the provider into something to do. The log gets no text of the conversation.
func (s *Service) explain(err error) error {
	var api *anthropic.Error
	if !errors.As(err, &api) {
		if errors.Is(err, context.DeadlineExceeded) {
			return Problem("A resposta demorou demais. Faça uma pergunta mais específica.")
		}
		s.log.Error("chat: provider unreachable", "type", fmt.Sprintf("%T", err))
		return Problem("O Mimic não alcançou o provedor da IA. Confira se o servidor acessa api.anthropic.com.")
	}
	s.log.Error("chat: provider refused", "status", api.StatusCode, "type", api.Type(), "request_id", api.RequestID)
	if api.ErrorCode() == anthropic.ErrorCodeEnforcedSpendLimitReached {
		return Problem("A conta da IA chegou ao limite de gasto do mês.")
	}
	// An error in the middle of the answer has no status, only the type.
	switch kind := string(api.Type()); {
	case api.StatusCode == http.StatusUnauthorized, kind == "authentication_error":
		return ErrKey
	case api.StatusCode == http.StatusPaymentRequired, kind == "billing_error":
		return Problem("A conta da IA está sem crédito. Confira a cobrança no provedor.")
	case api.StatusCode == http.StatusForbidden, api.StatusCode == http.StatusNotFound, kind == "permission_error", kind == "not_found_error":
		return Problem("A chave não tem acesso a este modelo. Escolha outro em Configurações, Chat com IA.")
	case api.StatusCode == http.StatusTooManyRequests, kind == "rate_limit_error":
		return Problem("A conta da IA chegou ao limite de uso. Aguarde um minuto e tente de novo.")
	case api.StatusCode == 529, kind == "overloaded_error":
		return Problem("O provedor da IA está sobrecarregado. Tente de novo em instantes.")
	}
	return errGeneric
}

/* ---------- questions ---------- */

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
func (s *Service) conversation(history []Message) ([]anthropic.BetaMessageParam, error) {
	if len(history) == 0 || len(history) > maxHistory || len(history)%2 == 0 {
		return nil, ErrConversation
	}
	size := 0
	out := make([]anthropic.BetaMessageParam, 0, len(history))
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
			out = append(out, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(text)))
		case i%2 == 1 && m.Role == "assistant":
			out = append(out, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(text)}}})
		default:
			return nil, ErrConversation
		}
	}
	return out, nil
}

func (s *Service) toolParams() []anthropic.BetaToolUnionParam {
	var out []anthropic.BetaToolUnionParam
	add := func(name, description string, properties any, required []string) {
		out = append(out, anthropic.BetaToolUnionParam{OfTool: &anthropic.BetaToolParam{
			Name: name, Description: anthropic.String(description),
			InputSchema:         anthropic.BetaToolInputSchemaParam{Properties: properties, Required: required, ExtraFields: map[string]any{"additionalProperties": false}},
			EagerInputStreaming: anthropic.Bool(true), // Toolbox.Call validates the input
		}})
	}
	for _, t := range s.tools.Tools {
		add(t.Name, t.Description, t.Schema.Properties, t.Schema.Required)
	}
	add(showBackup, "Mostra na tela os botões para a pessoa abrir ou baixar o backup atual de um equipamento. Use quando pedirem o backup ou a configuração inteira.",
		map[string]any{"dispositivo_id": map[string]any{"type": "integer"}}, []string{"dispositivo_id"})
	return out
}

// steps are what the screen shows while the model works.
var steps = map[string]string{
	"listar_dispositivos": "Procurando o equipamento", "resumo_dispositivo": "Consultando o equipamento",
	"ler_configuracao": "Lendo a configuração", "buscar_configuracao": "Buscando nas configurações",
	"comparar_backups": "Comparando versões", "consultar_inventario": "Consultando o inventário", //nolint:misspell // Portuguese tool name.
	"listar_caminhos": "Vendo os caminhos", "mapear_vizinhanca": "Vendo as ligações",
	"listar_achados": "Vendo os achados", "enderecos_livres": "Procurando endereços livres", showBackup: "Separando o backup",
}

// Ask answers the last message of the conversation. emit receives the pieces and is never called at the same
// time twice. The error is a Problem when it can be shown.
func (s *Service) Ask(ctx context.Context, userID int64, history []Message, emit func(Event)) error {
	messages, err := s.conversation(history)
	if err != nil {
		return err
	}
	key, model, err := s.credentials(ctx)
	if err != nil {
		return err
	}
	if !s.allow(userID) {
		return ErrLimit
	}
	if err := audit.Log(ctx, s.q, audit.Actor{UserID: userID}, "chat_pergunta", "", map[string]any{"modelo": model}); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeLimit)
	defer cancel()
	defer context.AfterFunc(s.stop, cancel)()

	client := s.client(key)
	params := anthropic.BetaMessageNewParams{
		Model: model, MaxTokens: maxTokens, Messages: messages, Tools: s.toolParams(),
		System:       []anthropic.BetaTextBlockParam{{Text: instructions, CacheControl: anthropic.NewBetaCacheControlEphemeralParam()}},
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortMedium},
		CacheControl: anthropic.NewBetaCacheControlEphemeralParam(), // each round reads the previous ones from cache
	}
	if model != haiku {
		// Firewalls and keys can look like an attack to the safety filter. Another model then answers in the same call.
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}
	for range maxRounds {
		reply, err := stream(ctx, client, params, emit)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return err
			}
			return s.explain(err)
		}
		switch reply.StopReason {
		case anthropic.BetaStopReasonEndTurn, anthropic.BetaStopReasonStopSequence:
			return nil
		case anthropic.BetaStopReasonToolUse:
		case anthropic.BetaStopReasonMaxTokens:
			return Problem("A resposta ficou grande demais e parou aqui. Peça uma parte por vez.")
		case anthropic.BetaStopReasonRefusal:
			return Problem("A IA não quis responder a este pedido. Tente explicar de outro jeito.")
		case anthropic.BetaStopReasonModelContextWindowExceeded:
			return Problem("A conversa ficou grande demais. Comece uma nova.")
		default:
			return errGeneric
		}
		content := afterFallback(reply.Content)
		echo := &anthropic.BetaAssistantMessageParam{}
		var results []anthropic.BetaContentBlockParamUnion
		for _, block := range content {
			echo.Content = append(echo.Content, block.ToParam())
			if use, ok := block.AsAny().(anthropic.BetaToolUseBlock); ok {
				text, failed := s.use(ctx, userID, use.Name, json.RawMessage(use.JSON.Input.Raw()), emit)
				results = append(results, anthropic.NewBetaToolResultBlock(use.ID, text, failed))
			}
		}
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return s.explain(ctx.Err())
			}
			return ctx.Err()
		}
		if len(results) == 0 {
			return errGeneric
		}
		params.Messages = append(params.Messages, anthropic.BetaMessageParam{OfAssistant: echo}, anthropic.NewBetaUserMessage(results...))
	}
	return Problem("A pergunta exigiu consultas demais. Cite o equipamento ou o local para ir direto ao ponto.")
}

// stream sends the text as it arrives and returns the complete message.
func stream(ctx context.Context, client anthropic.Client, params anthropic.BetaMessageNewParams, emit func(Event)) (anthropic.BetaMessage, error) {
	var message anthropic.BetaMessage
	events := client.Beta.Messages.NewStreaming(ctx, params)
	defer func() { _ = events.Close() }()
	wrote := false
	for events.Next() {
		event := events.Current()
		if err := message.Accumulate(event); err != nil {
			return message, err
		}
		if delta, ok := event.AsAny().(anthropic.BetaRawContentBlockDeltaEvent); ok {
			if text, ok := delta.Delta.AsAny().(anthropic.BetaTextDelta); ok && text.Text != "" {
				emit(Event{Type: "text", Text: text.Text})
				wrote = true
			}
		}
	}
	if err := events.Err(); err != nil {
		return message, err
	}
	if wrote && message.StopReason == anthropic.BetaStopReasonToolUse {
		emit(Event{Type: "text", Text: "\n\n"}) // the text of the next round is another paragraph
	}
	return message, nil
}

// afterFallback removes what the API does not take back when another model finished the answer:
// the reasoning and the tool calls from before the switch.
func afterFallback(content []anthropic.BetaContentBlockUnion) []anthropic.BetaContentBlockUnion {
	last := -1
	for i, block := range content {
		if block.Type == "fallback" {
			last = i
		}
	}
	out := make([]anthropic.BetaContentBlockUnion, 0, len(content))
	for i, block := range content {
		if i >= last || block.Type == "text" || block.Type == "fallback" {
			out = append(out, block)
		}
	}
	return out
}

func (s *Service) use(ctx context.Context, userID int64, name string, args json.RawMessage, emit func(Event)) (string, bool) {
	if label := steps[name]; label != "" {
		emit(Event{Type: "step", Text: label})
	}
	if name != showBackup {
		return s.tools.Call(ctx, userID, name, args)
	}
	// The model gets only the confirmation. The file goes from the server to the person, with their own login.
	text, failed := s.tools.Call(ctx, userID, "resumo_dispositivo", args)
	if failed {
		return text, true
	}
	var device struct {
		ID     int64  `json:"dispositivo_id"`
		Name   string `json:"nome"`
		Backup *int64 `json:"backup_id"`
		Status string `json:"situacao"`
	}
	if err := json.Unmarshal([]byte(text), &device); err != nil {
		return "Não foi possível abrir o equipamento.", true
	}
	if device.Backup == nil {
		return "Este equipamento não tem backup liberado. Situação: " + device.Status + ".", true
	}
	emit(Event{Type: "backup", Backup: &Backup{DeviceID: device.ID, BackupID: *device.Backup, Name: device.Name}})
	return "Os botões do backup de " + device.Name + " já estão na tela.", false
}
