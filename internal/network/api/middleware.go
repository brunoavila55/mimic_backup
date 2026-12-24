package httpapi

import (
	"net/http"
	"runtime/debug"

	"mimic/internal/access"
)

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler { //nolint:errorlint // v is any, compared by identity as net/http does
					panic(v)
				}
				s.Log.Error("panic", "path", r.URL.Path, "stack", string(debug.Stack()))
				writeError(w, http.StatusInternalServerError, "erro_interno", "Algo deu errado no servidor. Tente de novo em instantes.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if session(r).UserID == 0 {
			writeError(w, http.StatusUnauthorized, "sem_sessao", "Entre com seu usuário para continuar.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

const readOnly = "Seu usuário só pode consultar. Peça a um administrador o perfil Operador."

// writersOnly lets every role read, and only those who manage nodes change anything.
func writersOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !session(r).can(access.ManageNodes) {
			writeError(w, http.StatusForbidden, "sem_permissao", readOnly)
			return
		}
		next.ServeHTTP(w, r)
	})
}
