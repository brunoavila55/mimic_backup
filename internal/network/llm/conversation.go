package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Message is one entry of a conversation in the OpenAI format. Content is always sent, because some
// servers refuse a message without it.
type Message struct {
	Role       string     `json:"role"` // system, user, assistant or tool
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall is a query the model wants. Arguments is JSON written by the model, so it must be validated.
type ToolCall struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function Function `json:"function"`
}

// Function is the name and the arguments of a call.
type Function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool describes a query offered to the model. Parameters is a JSON Schema.
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters"`
}

// Reply is a complete answer of one round.
type Reply struct {
	Text      string
	ToolCalls []ToolCall
	Truncated bool // reached the limit of tokens
}

const maxReplyBytes = 4 << 20

var errInterrupted = &Error{"A resposta da LLM foi interrompida. Tente de novo."}

// piece is a part of the answer when streaming, or the whole answer when the server does not stream.
type piece struct {
	Content   json.RawMessage `json:"content"`
	ToolCalls []struct {
		Index    *int   `json:"index"`
		ID       string `json:"id"`
		Function struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

type chunk struct {
	Error   json.RawMessage `json:"error"`
	Choices []struct {
		Delta        *piece `json:"delta"`
		Message      *piece `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

// Converse runs one round of a conversation with tools. onText receives the visible text as it arrives.
func Converse(ctx context.Context, s Settings, messages []Message, tools []Tool, onText func(string)) (Reply, error) {
	type offered struct {
		Type     string `json:"type"`
		Function Tool   `json:"function"`
	}
	request := map[string]any{"model": s.Model, "temperature": 0, "max_tokens": 4096, "stream": true, "messages": messages}
	if len(tools) > 0 {
		list := make([]offered, len(tools))
		for i, t := range tools {
			list[i] = offered{"function", t}
		}
		request["tools"] = list
	}
	resp, err := post(ctx, s, request)
	if err != nil {
		return Reply{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return Reply{}, &Error{"A LLM não aceitou o pedido. O chat precisa de um modelo que use ferramentas (function calling) e tenha contexto grande."}
	default:
		return Reply{}, refused(resp.StatusCode)
	}

	b := builder{onText: onText, position: map[int]int{}}
	body := io.LimitReader(resp.Body, maxReplyBytes)
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		raw, err := io.ReadAll(body)
		if err != nil {
			return Reply{}, interrupted(ctx, err)
		}
		// Some servers stream without saying so.
		if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("data:")) {
			if err := b.add(raw); err != nil {
				return Reply{}, err
			}
			return b.reply()
		}
		body = bytes.NewReader(raw)
	}
	lines := bufio.NewScanner(body)
	lines.Buffer(nil, maxReplyBytes)
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			b.finished = true
			break
		}
		if err := b.add([]byte(data)); err != nil {
			return Reply{}, err
		}
	}
	if err := lines.Err(); err != nil {
		return Reply{}, interrupted(ctx, err)
	}
	return b.reply()
}

type builder struct {
	onText    func(string)
	raw       strings.Builder
	shown     int // bytes of the visible text already sent
	calls     []ToolCall
	position  map[int]int // index given by the server to position in calls
	finished  bool
	truncated bool
}

func (b *builder) add(data []byte) error {
	var c chunk
	if json.Unmarshal(data, &c) != nil {
		return &Error{"A resposta não tem o formato esperado. O endereço precisa ser compatível com a API da OpenAI."}
	}
	if len(c.Error) > 0 && string(c.Error) != "null" {
		return errInterrupted
	}
	if len(c.Choices) == 0 {
		return nil // only the count of tokens
	}
	choice := c.Choices[0]
	if choice.FinishReason != "" {
		b.finished = true
		b.truncated = choice.FinishReason == "length"
	}
	p := choice.Delta
	if p == nil {
		p = choice.Message
	}
	if p == nil {
		return nil
	}
	var text string
	if json.Unmarshal(p.Content, &text) == nil && text != "" {
		b.raw.WriteString(text)
		b.show(false)
	}
	for i, t := range p.ToolCalls {
		index := i
		if t.Index != nil {
			index = *t.Index
		}
		at, known := b.position[index]
		// Some servers repeat the index in calls that are different.
		if !known || t.ID != "" && b.calls[at].ID != "" && b.calls[at].ID != t.ID {
			at = len(b.calls)
			b.position[index] = at
			b.calls = append(b.calls, ToolCall{Type: "function"})
		}
		call := &b.calls[at]
		if t.ID != "" {
			call.ID = t.ID
		}
		if t.Function.Name != "" {
			call.Function.Name = t.Function.Name
		}
		var part string
		if json.Unmarshal(t.Function.Arguments, &part) == nil {
			call.Function.Arguments += part
		} else {
			call.Function.Arguments += string(t.Function.Arguments) // some servers send the object itself
		}
	}
	return nil
}

// show sends what is new in the visible text.
func (b *builder) show(end bool) {
	text := visible(b.raw.String(), end)
	if len(text) > b.shown {
		b.onText(text[b.shown:])
		b.shown = len(text)
	}
}

// visible removes the reasoning some models write between <think> tags. Before the end, a piece that
// may still become a tag is held back.
func visible(raw string, end bool) string {
	const open = "<think>"
	text := thinking.ReplaceAllString(raw, "")
	if i := strings.Index(text, open); i >= 0 {
		text = text[:i]
	} else if !end {
		for n := min(len(open)-1, len(text)); n > 0; n-- {
			if strings.HasSuffix(text, open[:n]) {
				text = text[:len(text)-n]
				break
			}
		}
	}
	return strings.TrimLeft(text, "\r\n ")
}

func (b *builder) reply() (Reply, error) {
	if !b.finished {
		return Reply{}, errInterrupted
	}
	b.show(true)
	for i := range b.calls {
		if b.calls[i].ID == "" {
			b.calls[i].ID = fmt.Sprintf("call_%d", i)
		}
	}
	return Reply{Text: visible(b.raw.String(), true), ToolCalls: b.calls, Truncated: b.truncated}, nil
}

func interrupted(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if e, ok := errors.AsType[interface {
		error
		Timeout() bool
	}](err); ok && e.Timeout() {
		return &Error{"A LLM demorou demais para responder."}
	}
	return errInterrupted
}

// post sends a request. The caller reads the status and closes the body.
func post(ctx context.Context, s Settings, request any) (*http.Response, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint(), bytes.NewReader(body))
	if err != nil {
		return nil, &Error{"O endereço da LLM é inválido."}
	}
	req.Header.Set("Content-Type", "application/json")
	if s.Key != "" {
		req.Header.Set("Authorization", "Bearer "+s.Key)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if e, ok := errors.AsType[*url.Error](err); ok && e.Timeout() {
			return nil, &Error{"A LLM demorou demais para responder."}
		}
		return nil, &Error{"Sem resposta da LLM. Confira o endereço e se o servidor do Mimic chega até ela."}
	}
	return resp, nil
}

func refused(status int) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &Error{"A LLM recusou a chave. Confira a chave e a permissão dela."}
	case http.StatusNotFound:
		return &Error{"Endereço ou modelo não encontrado na LLM."}
	case http.StatusTooManyRequests:
		return &Error{"A cota da LLM acabou ou há pedidos demais. Tente mais tarde."}
	}
	return &Error{fmt.Sprintf("A LLM respondeu com o erro %d. Confira o modelo.", status)}
}
