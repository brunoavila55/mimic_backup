//nolint:misspell // Portuguese tool names.
package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/testdb"
)

const testKey = "sk-ant-test-synthetic"

// provider imitates the API: each call to /v1/messages gets the next answer of the script.
type provider struct {
	*httptest.Server
	mu       sync.Mutex
	script   []string // stream bodies
	requests []string
}

func (p *provider) handle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+testKey {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/models/") {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"type":"model","id":%q,"display_name":"x","created_at":"2026-01-01T00:00:00Z"}`, strings.TrimPrefix(r.URL.Path, "/v1/models/"))
		return
	}
	body, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, string(body))
	w.Header().Set("Content-Type", "text/event-stream")
	next := p.script[0]
	if len(p.script) > 1 {
		p.script = p.script[1:]
	}
	_, _ = io.WriteString(w, next)
}

func sse(events ...string) string {
	var b strings.Builder
	for _, e := range events {
		var head struct{ Type string }
		_ = json.Unmarshal([]byte(e), &head)
		fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", head.Type, e)
	}
	return b.String()
}

const start = `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-6","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}`

func stop(reason string) string {
	return fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q,"stop_sequence":null},"usage":{"output_tokens":5}}`, reason)
}

func text(i int, s string) []string {
	return []string{fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"text","text":""}}`, i),
		fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%q}}`, i, s),
		fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i)}
}

func thinking(i int, signature string) []string {
	return []string{fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"thinking","thinking":"","signature":""}}`, i),
		fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"signature_delta","signature":%q}}`, i, signature),
		fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i)}
}

func tool(i int, id, name, input string) []string {
	return []string{fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":%q,"name":%q,"input":{}}}`, i, id, name),
		fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%q}}`, i, input),
		fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i)}
}

func reply(reason string, blocks ...[]string) string {
	events := []string{start}
	for _, b := range blocks {
		events = append(events, b...)
	}
	return sse(append(events, stop(reason), `{"type":"message_stop"}`)...)
}

func setup(t *testing.T, script ...string) (*Service, *provider, *pgxpool.Pool) {
	t.Helper()
	t.Setenv("SECRET_KEY", strings.Repeat("s", 32))
	db := testdb.New(t)
	if _, err := db.Exec(t.Context(), `INSERT INTO public.users(username) VALUES ('ana');
 INSERT INTO devices(name) VALUES ('POP-NORTE'),('sem-backup');
 INSERT INTO backups(device_id,version,uploaded_by,filename,hostname,sha256,original_encrypted,masked_text,line_count,mcp_liberado)
 VALUES (1,1,1,'x','x','-','ORIGINAL-SECRET','address=192.0.2.1/30'||chr(10)||'password=[SEGREDO:senha:00000000]',2,true)`); err != nil {
		t.Fatal(err)
	}
	p := &provider{script: script}
	p.Server = httptest.NewServer(http.HandlerFunc(p.handle))
	t.Cleanup(p.Close)
	s := New(db, []byte("test"), slog.New(slog.DiscardHandler), option.WithBaseURL(p.URL), option.WithMaxRetries(0))
	return s, p, db
}

func ask(t *testing.T, s *Service, question string) (string, []Event, error) {
	t.Helper()
	var answer strings.Builder
	var events []Event
	err := s.Ask(t.Context(), 1, []Message{{"user", question}}, func(e Event) {
		events = append(events, e)
		if e.Type == "text" {
			answer.WriteString(e.Text)
		}
	})
	return answer.String(), events, err
}

func TestSettings(t *testing.T) {
	s, _, db := setup(t)
	if _, _, err := ask(t, s, "oi"); !errors.Is(err, ErrNotConfigured) {
		t.Fatal("answered without a key:", err)
	}
	if err := s.Save(t.Context(), 1, "", DefaultModel); err == nil {
		t.Error("saved without a key")
	}
	if err := s.Save(t.Context(), 1, "wrong", DefaultModel); !errors.Is(err, ErrKey) {
		t.Error("a refused key was not explained:", err)
	}
	if err := s.Save(t.Context(), 1, testKey, "gpt"); err == nil {
		t.Error("saved an unknown model")
	}
	if err := s.Save(t.Context(), 1, testKey, DefaultModel); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(t.Context(), 1, "", haiku); err != nil {
		t.Fatal("could not change only the model:", err)
	}
	got, err := s.Settings(t.Context())
	if err != nil || !got.Configured || got.Model != haiku || got.UpdatedBy != "ana" {
		t.Fatalf("settings: %+v %v", got, err)
	}
	var stored, recorded string
	if err := db.QueryRow(t.Context(), `SELECT (SELECT api_key_encrypted FROM assistant_settings), (SELECT string_agg(detail::text, ' ') FROM audit_log)`).Scan(&stored, &recorded); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(stored+recorded+string(raw), testKey) {
		t.Error("the key is readable")
	}
	if err := s.Remove(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Settings(t.Context()); got.Configured {
		t.Error("the chat is still on")
	}
}

func TestAnswerUsesToolsAndNeverTheOriginal(t *testing.T) {
	s, p, _ := setup(t,
		reply("tool_use", thinking(0, "sig-one"), text(1, "Vou ver."), tool(2, "t1", "buscar_configuracao", `{"texto":"password"}`), tool(3, "t2", showBackup, `{"dispositivo_id":1}`)),
		reply("tool_use", tool(0, "t3", showBackup, `{"dispositivo_id":2}`), tool(1, "t4", "gravar_inventario", `{}`)),
		reply("end_turn", text(0, "Pronto.")))
	if err := s.Save(t.Context(), 1, testKey, DefaultModel); err != nil {
		t.Fatal(err)
	}
	answer, events, err := ask(t, s, "quero o backup do norte\npassword=segredo-da-pessoa")
	if err != nil {
		t.Fatal(err)
	}
	if answer != "Vou ver.\n\nPronto." {
		t.Errorf("answer: %q", answer)
	}
	var cards []Backup
	for _, e := range events {
		if e.Backup != nil {
			cards = append(cards, *e.Backup)
		}
	}
	if len(cards) != 1 || cards[0] != (Backup{DeviceID: 1, BackupID: 1, Name: "POP-NORTE"}) {
		t.Errorf("cards: %+v", cards)
	}
	if len(p.requests) != 3 {
		t.Fatal("requests:", len(p.requests))
	}
	all := strings.Join(p.requests, "\n")
	for _, secret := range []string{"ORIGINAL-SECRET", "segredo-da-pessoa", testKey} {
		if strings.Contains(all, secret) {
			t.Errorf("%s left the server", secret)
		}
	}
	for _, want := range []string{"sig-one", "[SEGREDO:senha:00000000]", `"fallbacks":"default"`} {
		if !strings.Contains(p.requests[1], want) {
			t.Errorf("the second request has no %s", want)
		}
	}
	var last struct {
		Messages []struct {
			Role    string
			Content []struct {
				Type      string
				ToolUseID string `json:"tool_use_id"`
				IsError   bool   `json:"is_error"`
			}
		}
	}
	if err := json.Unmarshal([]byte(p.requests[2]), &last); err != nil {
		t.Fatal(err)
	}
	if len(last.Messages) != 5 || len(last.Messages[2].Content) != 2 || last.Messages[2].Content[0].ToolUseID != "t1" {
		t.Fatalf("history: %+v", last.Messages)
	}
	for _, r := range last.Messages[4].Content {
		if !r.IsError {
			t.Errorf("%s should have failed", r.ToolUseID)
		}
	}
}

func TestFallbackKeepsOnlyWhatTheAPIAccepts(t *testing.T) {
	fallback := []string{`{"type":"content_block_start","index":2,"content_block":{"type":"fallback","from":{"model":"claude-opus-5-6"},"to":{"model":"claude-opus-4-8"},"trigger":{"type":"refusal","category":"cyber"}}}`, `{"type":"content_block_stop","index":2}`}
	s, p, _ := setup(t,
		reply("tool_use", thinking(0, "sig-old"), tool(1, "old", "listar_achados", `{}`), fallback, tool(3, "new", "listar_dispositivos", `{}`)),
		reply("end_turn", text(0, "ok")))
	if err := s.Save(t.Context(), 1, testKey, DefaultModel); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ask(t, s, "teste"); err != nil {
		t.Fatal(err)
	}
	if r := p.requests[1]; strings.Contains(r, "sig-old") || strings.Contains(r, `"old"`) || !strings.Contains(r, `"new"`) || !strings.Contains(r, `"type":"fallback"`) {
		t.Error("wrong echo:", r)
	}
}

func TestEndingsAreExplained(t *testing.T) {
	overloaded := sse(start, `{"type":"error","error":{"type":"overloaded_error","message":"x"}}`)
	for reason, script := range map[string]string{
		"parou aqui": reply("max_tokens", tool(0, "t1", "listar_dispositivos", `{"local":"a`)), "não quis": reply("refusal"),
		"sobrecarregado": overloaded, "consultas demais": reply("tool_use", tool(0, "t1", "listar_dispositivos", `{}`)),
	} {
		t.Run(reason, func(t *testing.T) {
			s, _, _ := setup(t, script)
			if err := s.Save(t.Context(), 1, testKey, DefaultModel); err != nil {
				t.Fatal(err)
			}
			var problem Problem
			if _, _, err := ask(t, s, "teste"); !errors.As(err, &problem) || !strings.Contains(err.Error(), reason) {
				t.Error(err)
			}
		})
	}
}

func TestConversationLimits(t *testing.T) {
	s := &Service{}
	for name, h := range map[string][]Message{
		"empty": nil, "ends with the AI": {{"user", "a"}, {"assistant", "b"}}, "wrong order": {{"assistant", "a"}},
		"other role": {{"system", "a"}}, "blank": {{"user", " "}}, "too long": {{"user", strings.Repeat("a", maxChars+1)}},
	} {
		if _, err := s.conversation(h); !errors.Is(err, ErrConversation) {
			t.Errorf("%s was accepted", name)
		}
	}
	if m, err := s.conversation([]Message{{"user", "a"}, {"assistant", "b"}, {"user", "c"}}); err != nil || len(m) != 3 {
		t.Error(m, err)
	}
	q := New(nil, nil, slog.New(slog.DiscardHandler))
	for range hourlyLimit {
		if !q.allow(1) {
			t.Fatal("refused too early")
		}
	}
	if q.allow(1) || !q.allow(2) {
		t.Error("the limit is not per person")
	}
}

