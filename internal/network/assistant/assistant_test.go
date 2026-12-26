//nolint:misspell // Portuguese tool names.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mimic/internal/network/llm"
	"mimic/internal/network/testdb"
)

func text(s string) string { return fmt.Sprintf(`{"content":%q}`, s) }

func calls(pairs ...string) string {
	var list []string
	for i := 0; i < len(pairs); i += 2 {
		list = append(list, fmt.Sprintf(`{"index":%d,"id":"t%d","type":"function","function":{"name":%q,"arguments":%q}}`, i/2, i/2, pairs[i], pairs[i+1]))
	}
	return `{"tool_calls":[` + strings.Join(list, ",") + `]}`
}

func reply(finish string, deltas ...string) string {
	var b strings.Builder
	for _, d := range deltas {
		fmt.Fprintf(&b, "data: {\"choices\":[{\"index\":0,\"delta\":%s,\"finish_reason\":null}]}\n\n", d)
	}
	fmt.Fprintf(&b, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", finish)
	return b.String()
}

// setup answers each request with the next part of the script. The last one repeats.
func setup(t *testing.T, script ...string) (*Service, *[]string) {
	t.Helper()
	db := testdb.New(t)
	if _, err := db.Exec(t.Context(), `INSERT INTO public.users(username) VALUES ('ana');
 INSERT INTO devices(name) VALUES ('POP-NORTE'),('sem-backup');
 INSERT INTO backups(device_id,version,uploaded_by,filename,hostname,sha256,original_encrypted,masked_text,line_count,mcp_liberado)
 VALUES (1,1,1,'x','x','-','ORIGINAL-SECRET','/ip address'||chr(10)||'add address=192.0.2.1/30 interface=ether1 comment="PTP Sul"'||chr(10)||'/system script add source=TEXT-OF-THE-CONFIG',3,true)`); err != nil {
		t.Fatal(err)
	}
	requests := &[]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*requests = append(*requests, string(body))
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, script[min(len(*requests), len(script))-1])
	}))
	t.Cleanup(server.Close)
	s := New(db, []byte("test"), slog.New(slog.DiscardHandler), func(context.Context) (*llm.Settings, error) {
		return &llm.Settings{Provider: llm.SelfHost, BaseURL: server.URL + "/v1", Model: "m"}, nil
	})
	return s, requests
}

func ask(t *testing.T, s *Service, question string) (string, []Backup, error) {
	t.Helper()
	var answer strings.Builder
	var cards []Backup
	err := s.Ask(t.Context(), 1, []Message{{"user", question}}, func(e Event) {
		if e.Type == "text" {
			answer.WriteString(e.Text)
		}
		if e.Backup != nil {
			cards = append(cards, *e.Backup)
		}
	})
	return answer.String(), cards, err
}

func TestAnswerUsesToolsAndNeverTheConfiguration(t *testing.T) {
	s, requests := setup(t,
		reply("tool_calls", text("Vou ver."), calls("consultar_portas", `{"dispositivo_id":1}`, showBackup, `{"dispositivo_id":1}`)),
		reply("tool_calls", calls(showBackup, `{"dispositivo_id":2}`, "ler_configuracao", `{"backup_id":1}`)),
		reply("stop", text("Pronto.")))
	answer, cards, err := ask(t, s, "quero o backup do norte\npassword=segredo-da-pessoa")
	if err != nil {
		t.Fatal(err)
	}
	if answer != "Vou ver.\n\nPronto." {
		t.Errorf("answer: %q", answer)
	}
	if len(cards) != 1 || cards[0] != (Backup{DeviceID: 1, BackupID: 1, Name: "POP-NORTE"}) {
		t.Errorf("cards: %+v", cards)
	}
	if len(*requests) != 3 {
		t.Fatal("requests:", len(*requests))
	}
	all := strings.Join(*requests, "\n")
	for _, private := range []string{"ORIGINAL-SECRET", "segredo-da-pessoa", "TEXT-OF-THE-CONFIG"} {
		if strings.Contains(all, private) {
			t.Errorf("%s left the server", private)
		}
	}
	var last struct{ Messages []llm.Message }
	if err := json.Unmarshal([]byte((*requests)[2]), &last); err != nil {
		t.Fatal(err)
	}
	m := last.Messages // system, question, calls, 2 results, calls, 2 results
	if len(m) != 8 || m[0].Role != "system" || len(m[2].ToolCalls) != 2 || m[3].ToolCallID != "t0" || m[4].ToolCallID != "t1" {
		t.Fatalf("history: %+v", m)
	}
	if !strings.Contains(m[3].Content, "PTP Sul") || !strings.Contains(m[3].Content, "192.0.2.1/30") {
		t.Error("ports:", m[3].Content)
	}
	if !strings.Contains(m[6].Content, "não tem backup") || !strings.Contains(m[7].Content, "não existe") {
		t.Error("refusals:", m[6].Content, m[7].Content)
	}
}

func TestEndingsAreExplained(t *testing.T) {
	for reason, script := range map[string]string{
		"parou aqui": reply("length", calls("listar_dispositivos", `{"local":"a`)), "não respondeu": reply("stop"),
		"interrompida": `data: {"choices":[{"delta":{"content":"a"}}]}` + "\n\n", "consultas demais": reply("tool_calls", calls("listar_dispositivos", `{}`)),
	} {
		t.Run(reason, func(t *testing.T) {
			s, _ := setup(t, script)
			var problem Problem
			if _, _, err := ask(t, s, "teste"); !errors.As(err, &problem) || !strings.Contains(err.Error(), reason) {
				t.Error(err)
			}
		})
	}
}

func TestConversationLimits(t *testing.T) {
	off := New(nil, nil, slog.New(slog.DiscardHandler), func(context.Context) (*llm.Settings, error) { return nil, nil })
	if _, _, err := ask(t, off, "oi"); !errors.Is(err, ErrNotConfigured) {
		t.Error("answered without an LLM:", err)
	}
	for name, h := range map[string][]Message{
		"empty": nil, "ends with the AI": {{"user", "a"}, {"assistant", "b"}}, "wrong order": {{"assistant", "a"}},
		"other role": {{"system", "a"}}, "blank": {{"user", " "}}, "too long": {{"user", strings.Repeat("a", maxChars+1)}},
	} {
		if _, err := off.conversation(h); !errors.Is(err, ErrConversation) {
			t.Errorf("%s was accepted", name)
		}
	}
	if m, err := off.conversation([]Message{{"user", "a"}, {"assistant", "b"}, {"user", "c"}}); err != nil || len(m) != 4 {
		t.Error(m, err)
	}
	for range hourlyLimit {
		if !off.allow(1) {
			t.Fatal("refused too early")
		}
	}
	if off.allow(1) || !off.allow(2) {
		t.Error("the limit is not per person")
	}
}
