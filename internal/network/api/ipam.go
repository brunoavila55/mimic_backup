package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"mimic/internal/access"
	"mimic/internal/network/ipam"
	"mimic/internal/network/llm"
)

// ipamRoutes registers the address plan. Everyone reads it.
func (s *Server) ipamRoutes(r chi.Router) {
	r.Get("/ipam", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.IPAM.Overview(r.Context())
		s.ipamAnswer(w, r, v, err)
	})
	r.Get("/ipam/view", func(w http.ResponseWriter, r *http.Request) {
		base, err := ipam.ParseNetwork(r.URL.Query().Get("prefix"))
		if err != nil {
			s.ipamAnswer(w, r, nil, err)
			return
		}
		size, err := strconv.Atoi(r.URL.Query().Get("size"))
		if err != nil {
			size = -1
		}
		v, err := s.IPAM.View(r.Context(), base, size)
		s.ipamAnswer(w, r, v, err)
	})
	r.Post("/ipam/networks", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Prefix string `json:"prefix"`
			Name   string `json:"name"`
		}
		if decode(w, r, &in) {
			s.ipamAnswer(w, r, nil, s.IPAM.AddNetwork(r.Context(), actor(r), in.Prefix, in.Name))
		}
	})
	r.Delete("/ipam/networks/{id}", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := pathID(w, r, "id"); ok {
			s.ipamAnswer(w, r, nil, s.IPAM.DeleteNetwork(r.Context(), actor(r), id))
		}
	})
	r.Post("/ipam/reservations", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Base   string `json:"base"`
			Prefix string `json:"prefix"`
			Name   string `json:"name"`
		}
		if decode(w, r, &in) {
			s.ipamAnswer(w, r, nil, s.IPAM.Reserve(r.Context(), actor(r), in.Base, in.Prefix, in.Name))
		}
	})
	r.Delete("/ipam/reservations/{id}", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := pathID(w, r, "id"); ok {
			s.ipamAnswer(w, r, nil, s.IPAM.Release(r.Context(), actor(r), id))
		}
	})
	r.Put("/ipam/labels", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Prefix string `json:"prefix"`
			Name   string `json:"name"`
		}
		if decode(w, r, &in) {
			s.ipamAnswer(w, r, nil, s.IPAM.SetLabel(r.Context(), actor(r), in.Prefix, in.Name))
		}
	})
	r.Post("/ipam/organize", func(w http.ResponseWriter, r *http.Request) {
		if !s.IPAM.Organize(actor(r)) {
			writeError(w, http.StatusConflict, "em_andamento", "A organização já está em andamento.")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// llmRoutes registers the settings of the LLM, for administrators, and the request in plain
// words, which only finds what the person could already open.
func (s *Server) llmRoutes(r chi.Router) {
	r.Post("/ask", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
		}
		if decode(w, r, &in) {
			v, err := s.IPAM.Ask(r.Context(), in.Text)
			s.ipamAnswer(w, r, v, err)
		}
	})
	r.Group(func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !session(r).can(access.ManageSystem) {
					writeError(w, http.StatusForbidden, "sem_permissao", "Só um administrador configura a LLM.")
					return
				}
				next.ServeHTTP(w, r)
			})
		})
		r.Get("/llm", func(w http.ResponseWriter, r *http.Request) {
			v, err := s.IPAM.Settings(r.Context())
			s.ipamAnswer(w, r, v, err)
		})
		r.Put("/llm", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Provider  string `json:"provider"`
				BaseURL   string `json:"base_url"`
				AccountID string `json:"account_id"`
				Model     string `json:"model"`
				Key       string `json:"key"`
			}
			if decode(w, r, &in) {
				s.ipamAnswer(w, r, nil, s.IPAM.SaveSettings(r.Context(), actor(r), llm.Settings(in)))
			}
		})
		r.Post("/llm/test", func(w http.ResponseWriter, r *http.Request) {
			s.ipamAnswer(w, r, nil, s.IPAM.Test(r.Context()))
		})
	})
}

func (s *Server) ipamAnswer(w http.ResponseWriter, r *http.Request, v any, err error) {
	if e, ok := errors.AsType[*ipam.Invalid](err); ok {
		writeError(w, http.StatusUnprocessableEntity, "invalido", e.Message)
		return
	}
	if e, ok := errors.AsType[*llm.Error](err); ok {
		writeError(w, http.StatusUnprocessableEntity, "llm", e.Message)
		return
	}
	switch {
	case err != nil:
		s.fail(w, r, err)
	case v == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusOK, v)
	}
}
