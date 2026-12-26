package handlers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"

	"mimic/internal/network"
	httpapi "mimic/internal/network/api"
	"mimic/internal/network/assistant"
)

// NetworkHandler connects the network module, written for net/http, to Fiber.
type NetworkHandler struct{ Module *network.Module }

const networkTimeout = 60 * time.Second

func serveNetwork(c *fiber.Ctx, h http.Handler, user *httpapi.User) error {
	return adaptor.HTTPHandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Fiber reuses its request context after the answer, so it must not reach the database driver.
		ctx, cancel := context.WithTimeout(context.Background(), networkTimeout)
		defer cancel()
		if user != nil {
			ctx = httpapi.WithUser(ctx, *user)
		}
		h.ServeHTTP(w, r.WithContext(ctx))
	})(c)
}

// RegisterPublic adds what AI apps call from outside.
func (h *NetworkHandler) RegisterPublic(app *fiber.App) {
	public := func(c *fiber.Ctx) error { return serveNetwork(c, h.Module.Public, nil) }
	for _, path := range []string{"/mcp", "/oauth/register", "/oauth/token", "/oauth/revoke", "/.well-known/*"} {
		app.All(path, public)
	}
}

// API runs after RequireAPIAuth, which identifies the user.
func (h *NetworkHandler) API(c *fiber.Ctx) error {
	id, _ := c.Locals("user_id").(uint)
	name, _ := c.Locals("username").(string)
	role, _ := c.Locals("role").(string)
	return serveNetwork(c, h.Module.API, &httpapi.User{UserID: int64(id), Username: name, Role: role}) //nolint:gosec // database id
}

// chatPulse is how often the answer proves that the person is still there. It also keeps proxies from closing it.
const chatPulse = 5 * time.Second

// Ask answers a question of the chat, one JSON object per line as the answer is written. It does not go
// through serveNetwork, which only delivers a complete answer.
func (h *NetworkHandler) Ask(c *fiber.Ctx) error {
	var in struct {
		Messages []assistant.Message `json:"messages"`
	}
	if err := json.Unmarshal(c.Body(), &in); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fiber.Map{"code": "pedido_invalido", "message": assistant.ErrConversation.Error()}})
	}
	id, _ := c.Locals("user_id").(uint)
	c.Set(fiber.HeaderContentType, "application/x-ndjson; charset=utf-8")
	c.Set(fiber.HeaderCacheControl, "no-store")
	c.Set("X-Accel-Buffering", "no") // NGINX would hold the answer until the end
	c.Context().SetBodyStreamWriter(func(w *bufio.Writer) {
		// Nothing from c may be used here: Fiber already reused it.
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		events := make(chan assistant.Event)
		go func() {
			defer close(events)
			emit := func(e assistant.Event) {
				select {
				case events <- e:
				case <-ctx.Done():
				}
			}
			defer func() {
				if v := recover(); v != nil {
					slog.Error("chat: panic", "value", v)
					emit(assistant.Event{Type: "error", Text: "Algo deu errado no servidor. Tente de novo em instantes."})
				}
			}()
			err := h.Module.Chat.Ask(ctx, int64(id), in.Messages, emit) //nolint:gosec // database id
			var problem assistant.Problem
			switch {
			case err == nil:
				emit(assistant.Event{Type: "done"})
			case errors.As(err, &problem):
				emit(assistant.Event{Type: "error", Text: problem.Error()})
			default:
				if !errors.Is(err, context.Canceled) {
					slog.Error("chat: failed", "error", err)
				}
				emit(assistant.Event{Type: "error", Text: "A resposta foi interrompida. Tente de novo."})
			}
		}()
		pulse := time.NewTicker(chatPulse)
		defer pulse.Stop()
		out := json.NewEncoder(w)
		for {
			var event assistant.Event
			var open bool
			select {
			case event, open = <-events:
				if !open {
					return
				}
			case <-pulse.C:
				event = assistant.Event{Type: "wait"}
			}
			if out.Encode(event) != nil || w.Flush() != nil {
				return // the person left or pressed stop
			}
		}
	})
	return nil
}

// Page serves the interface for the network routes, which exist only in React. It is stricter than the
// other pages because one of them approves the access of AI apps.
func (h *NetworkHandler) Page(c *fiber.Ctx) error {
	const index = "./frontend/dist/index.html"
	if _, err := os.Stat(index); err != nil {
		return c.Status(fiber.StatusServiceUnavailable).SendString("A interface não foi compilada")
	}
	c.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	c.Set(fiber.HeaderCacheControl, "no-cache")
	return c.SendFile(index)
}
