package llm

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func converse(t *testing.T, status int, kind, body string) (Reply, string, error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Error("wrong request:", r.URL.Path)
		}
		w.Header().Set("Content-Type", kind)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()
	var shown strings.Builder
	r, err := Converse(t.Context(), Settings{Provider: SelfHost, BaseURL: server.URL + "/v1", Model: "m", Key: "k"},
		[]Message{{Role: "user", Content: "oi"}}, []Tool{{Name: "a"}}, func(s string) { shown.WriteString(s) })
	return r, shown.String(), err
}

func delta(parts ...string) string {
	return `data: {"choices":[{"delta":` + strings.Join(parts, "}]}\n\ndata: {\"choices\":[{\"delta\":") + "}]}\n\ndata: [DONE]\n\n"
}

func TestConverseReadsTheVariationsOfServers(t *testing.T) {
	const events, plain = "text/event-stream", "application/json"
	for name, c := range map[string]struct{ kind, body, text, calls string }{
		"text in pieces":    {events, delta(`{"content":"a <"}`, `{"content":"b"}`, `{"content":null}`), "a <b", ""},
		"hidden reasoning":  {events, delta(`{"content":"<thi"}`, `{"content":"nk>no</think>\n\nyes"}`), "yes", ""},
		"open reasoning":    {events, delta(`{"content":"<think>no"}`), "", ""},
		"call in pieces":    {events, delta(`{"tool_calls":[{"index":0,"id":"x","function":{"name":"a","arguments":"{\"b\""}}]}`, `{"tool_calls":[{"index":0,"function":{"arguments":":1}"}}]}`), "", `x a {"b":1}`},
		"repeated index":    {events, delta(`{"tool_calls":[{"index":0,"id":"x","function":{"name":"a","arguments":"{}"}}]}`, `{"tool_calls":[{"index":0,"id":"y","function":{"name":"c","arguments":"{}"}}]}`), "", "x a {},y c {}"},
		"object, no id":     {events, delta(`{"tool_calls":[{"function":{"name":"a","arguments":{"b":1}}}]}`), "", `call_0 a {"b":1}`},
		"without streaming": {plain, `{"choices":[{"message":{"content":"oi","tool_calls":[{"id":"x","function":{"name":"a","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`, "oi", "x a {}"},
		"undeclared stream": {plain, delta(`{"content":"oi"}`), "oi", ""},
	} {
		r, shown, err := converse(t, 200, c.kind, c.body)
		var calls []string
		for _, k := range r.ToolCalls {
			calls = append(calls, k.ID+" "+k.Function.Name+" "+k.Function.Arguments)
		}
		if err != nil || r.Text != c.text || shown != c.text || strings.Join(calls, ",") != c.calls {
			t.Errorf("%s: %q %q %v %v", name, r.Text, shown, calls, err)
		}
	}
	for name, c := range map[string]struct {
		status     int
		body, want string
	}{
		"no tools": {400, `{}`, "ferramentas"}, "key": {401, `{}`, "chave"}, "cut": {200, `data: {"choices":[{"delta":{"content":"a"}}]}` + "\n\n", "interrompida"},
		"error in the stream": {200, `data: {"error":{"message":"x"}}` + "\n\n", "interrompida"}, "other format": {200, "data: <html>\n\n", "formato"},
	} {
		_, _, err := converse(t, c.status, events, c.body)
		if e, ok := errors.AsType[*Error](err); !ok || !strings.Contains(e.Message, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
