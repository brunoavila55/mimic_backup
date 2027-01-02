// Package httpapi serves the JSON API used by the web interface. The contract is in docs/api.md.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/access"
	"mimic/internal/network/audit"
	"mimic/internal/network/auth"
	"mimic/internal/network/diagnostics"
	"mimic/internal/network/ipam"
	"mimic/internal/network/metrics"
	"mimic/internal/network/store"
	"mimic/internal/network/unm"
)

// Config has what the handlers need from Mimic.
type Config struct {
	AppBaseURL       string // public address, without trailing slash
	EncryptionKey    []byte // 32 bytes
	RedactionHMACKey []byte
	MaxUploadBytes   int64
}

// Server holds the dependencies of the handlers.
type Server struct {
	Cfg  *Config
	DB   *pgxpool.Pool
	Q    *store.Queries
	Auth *auth.Service
	Log  *slog.Logger
	MCP  http.Handler // does its own authentication
	IPAM *ipam.Service
	// Confirm enters a node to see that its user cannot change anything.
	Confirm func(ctx context.Context, nodeID int64) error
	// Neighbors enters a node and reads who is connected to it.
	Neighbors func(ctx context.Context, nodeID int64) ([]diagnostics.Neighbor, error)
	// Zabbix reads the servers that people registered.
	Zabbix metrics.Zabbix
	// UNM keeps the backups that UNM2000 sends, and UNMPort is the port that it must use.
	UNM     *unm.Service
	UNMPort string
	// ReadMetrics reads devices now, without waiting for the next minute.
	ReadMetrics func(devices []int64) error
	// PingProblem is why pings are not being sent, or nil.
	PingProblem func() error
}

// User is the person logged in to Mimic. The host authenticates and passes it in the context.
type User struct {
	UserID         int64
	Username, Role string
}

// Name is what the screens show.
func (u User) Name() string { return u.Username }

type ctxKey struct{}

// WithUser returns a context for a request already authenticated by Mimic.
func WithUser(ctx context.Context, u User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

func session(r *http.Request) User { u, _ := r.Context().Value(ctxKey{}).(User); return u }

func (u User) can(p access.Permission) bool { return access.Allows(u.Role, p) }

// Prefix is where the API is mounted in Mimic.
const Prefix = "/api/v1/network"

// API serves the screens. Requests must carry a user (see WithUser); Mimic checks the origin.
func (s *Server) API() http.Handler {
	r := chi.NewRouter()
	r.Use(s.recoverPanics, noStore, requireUser)
	r.Route(Prefix, func(r chi.Router) {
		s.accountRoutes(r) // each route checks what the role can do
		s.askRoutes(r)
		r.Group(func(r chi.Router) {
			r.Use(writersOnly)
			s.backupRoutes(r)
			s.queueRoutes(r)
			s.deviceRoutes(r)
			s.topologyRoutes(r)
			s.mapRoutes(r)
			s.metricRoutes(r)
			s.zabbixRoutes(r)
			s.unmRoutes(r)
			s.ipamRoutes(r)
			s.findingRoutes(r)
			s.caseRoutes(r)
			s.overviewRoutes(r)
		})
	})
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "nao_encontrado", "Este endereço não existe.")
	})
	return r
}

// Public serves what does not use the login of Mimic, each with its own credential: /mcp and the
// login flow of AI apps, and the map on a TV.
func (s *Server) Public() http.Handler {
	r := chi.NewRouter()
	r.Use(s.recoverPanics)
	r.Handle("/mcp", s.MCP)
	r.With(noStore).Get("/tv/data", s.tvData)
	s.oauthRoutes(r)
	return r
}

// --- helpers shared by the handlers ---

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError sends a message in Portuguese that tells the user what to do.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]apiError{"error": {code, message}})
}

// fail handles unexpected errors. Not found and duplicates get a clear answer, the rest is logged.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusNotFound, "nao_encontrado", "Este registro não existe mais. Atualize a página.")
	case errors.As(err, &pg) && pg.Code == "23505":
		writeError(w, http.StatusConflict, "duplicado", "Já existe um registro igual.")
	case errors.Is(err, context.Canceled):
	default:
		// PostgreSQL errors can quote row values in Detail, so only code and message are logged.
		s.Log.Error("request failed", "path", r.URL.Path, "error", err.Error())
		writeError(w, http.StatusInternalServerError, "erro_interno", "Algo deu errado no servidor. Tente de novo em instantes.")
	}
}

// decode reads a JSON body of up to 1 MB. It answers the request itself when it returns false.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "pedido_invalido", "Os dados enviados não estão no formato esperado.")
		return false
	}
	return true
}

// pathID reads a numeric URL parameter. It answers the request itself when it returns false.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "nao_encontrado", "Este registro não existe.")
		return 0, false
	}
	return id, true
}

func actor(r *http.Request) audit.Actor { return audit.Actor{UserID: session(r).UserID} }
