package handlers

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"

	"mimic/internal/network"
	httpapi "mimic/internal/network/api"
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

// RegisterPublic adds what AI apps and TVs call without the login of Mimic.
func (h *NetworkHandler) RegisterPublic(app *fiber.App) {
	public := func(c *fiber.Ctx) error { return serveNetwork(c, h.Module.Public, nil) }
	for _, path := range []string{"/mcp", "/oauth/register", "/oauth/token", "/oauth/revoke", "/.well-known/*", "/tv/data"} {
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
