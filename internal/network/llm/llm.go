// Package llm talks to a model chosen by the administrator: one on the company's own server or
// one at Cloudflare. Both speak the OpenAI chat format. Its answers are only suggestions, and
// whoever calls must check them.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Providers.
const (
	SelfHost   = "selfhost"
	Cloudflare = "cloudflare"
)

// Settings is what a person configures. Key is in clear text only in memory.
type Settings struct {
	Provider, BaseURL, AccountID, Model, Key string
}

// Error has a message ready for the screen.
type Error struct{ Message string }

func (e *Error) Error() string { return e.Message }

var accountID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Clean validates and normalizes what the person typed.
func (s Settings) Clean() (Settings, error) {
	s.Model, s.Key = strings.TrimSpace(s.Model), strings.TrimSpace(s.Key)
	if s.Model == "" || len(s.Model) > 200 {
		return s, &Error{"Informe o nome do modelo."}
	}
	if strings.ContainsAny(s.Key, "\r\n") || len(s.Key) > 4000 {
		return s, &Error{"A chave não pode ter mais de uma linha."}
	}
	switch s.Provider {
	case Cloudflare:
		s.BaseURL = ""
		s.AccountID = strings.ToLower(strings.TrimSpace(s.AccountID))
		if !accountID.MatchString(s.AccountID) {
			return s, &Error{"O ID da conta da Cloudflare tem 32 letras e números."}
		}
	case SelfHost:
		s.AccountID = ""
		s.BaseURL = strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(s.BaseURL), "/"), "/chat/completions")
		u, err := url.Parse(s.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return s, &Error{"Informe o endereço completo, como http://192.0.2.10:11434/v1."}
		}
		if u.Path == "" {
			s.BaseURL += "/v1"
		}
	default:
		return s, &Error{"Escolha servidor próprio ou Cloudflare."}
	}
	return s, nil
}

// SameTarget says whether a stored key still goes to the same place.
func (s Settings) SameTarget(o Settings) bool {
	return s.Provider == o.Provider && s.BaseURL == o.BaseURL && s.AccountID == o.AccountID
}

func (s Settings) endpoint() string {
	if s.Provider == Cloudflare {
		return "https://api.cloudflare.com/client/v4/accounts/" + s.AccountID + "/ai/v1/chat/completions"
	}
	return s.BaseURL + "/chat/completions"
}

// A model on a server without a video card can take minutes.
var client = &http.Client{
	Timeout: 5 * time.Minute,
	// The key must not follow a redirect to another place.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var thinking = regexp.MustCompile(`(?s)<think>.*?</think>`)

// Chat sends one question and returns the text of the answer.
func Chat(ctx context.Context, s Settings, system, user string) (string, error) {
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	body, err := json.Marshal(map[string]any{
		"model": s.Model, "temperature": 0, "max_tokens": 4096, "stream": false,
		"messages": []message{{"system", system}, {"user", user}},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint(), bytes.NewReader(body))
	if err != nil {
		return "", &Error{"O endereço da LLM é inválido."}
	}
	req.Header.Set("Content-Type", "application/json")
	if s.Key != "" {
		req.Header.Set("Authorization", "Bearer "+s.Key)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if e, ok := errors.AsType[*url.Error](err); ok && e.Timeout() {
			return "", &Error{"A LLM demorou demais para responder."}
		}
		return "", &Error{"Sem resposta da LLM. Confira o endereço e se o servidor do Mimic chega até ela."}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", &Error{"A resposta da LLM foi interrompida."}
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", &Error{"A LLM recusou a chave. Confira a chave e a permissão dela."}
	case http.StatusNotFound:
		return "", &Error{"Endereço ou modelo não encontrado na LLM."}
	case http.StatusTooManyRequests:
		return "", &Error{"A cota da LLM acabou ou há pedidos demais. Tente mais tarde."}
	default:
		return "", &Error{fmt.Sprintf("A LLM respondeu com o erro %d. Confira o modelo.", resp.StatusCode)}
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
		return "", &Error{"A resposta não tem o formato esperado. O endereço precisa ser compatível com a API da OpenAI."}
	}
	content := out.Choices[0].Message.Content
	var text string
	if json.Unmarshal(content, &text) != nil {
		text = string(content) // some models answer with the object itself
	}
	return thinking.ReplaceAllString(text, ""), nil
}

// JSON asks for an object and reads it, trying twice because small models slip. It returns false
// when the model answered but not in the format.
func JSON(ctx context.Context, s Settings, system, user string, v any) (bool, error) {
	for range 2 {
		text, err := Chat(ctx, s, system, user)
		if err != nil {
			return false, err
		}
		from, to := strings.IndexByte(text, '{'), strings.LastIndexByte(text, '}')
		if from >= 0 && to > from && json.Unmarshal([]byte(text[from:to+1]), v) == nil {
			return true, nil
		}
	}
	return false, nil
}
