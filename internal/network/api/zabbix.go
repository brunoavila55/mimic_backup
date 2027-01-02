package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"mimic/internal/access"
	"mimic/internal/network/audit"
	"mimic/internal/network/metrics"
	"mimic/internal/network/store"
	"mimic/pkg/crypto"
)

// zabbixRoutes registers the Zabbix servers and which host each device is.
func (s *Server) zabbixRoutes(r chi.Router) {
	r.Get("/zabbix", s.listZabbix)
	r.Post("/zabbix", s.saveZabbix)
	r.Put("/zabbix/{id}", s.saveZabbix)
	r.Delete("/zabbix/{id}", s.deleteZabbix)
	r.Get("/zabbix/{id}/hosts", s.zabbixHosts)
	r.Get("/zabbix/{id}/matches", s.zabbixMatches)
	r.Post("/zabbix/{id}/devices", s.setZabbixHosts)

	r.Get("/devices/{id}/items", s.listItems)
	r.Get("/devices/{id}/items/{item}/history", s.itemHistory)
}

const mostHosts = 20_000

// failZabbix tells a person what Zabbix said, when it is something that they can solve.
func (s *Server) failZabbix(w http.ResponseWriter, r *http.Request, err error) {
	if known := metrics.Explain(err); known != nil {
		writeError(w, http.StatusBadGateway, "zabbix", known.Error())
		return
	}
	s.fail(w, r, err)
}

func (s *Server) listZabbix(w http.ResponseWriter, r *http.Request) {
	items, err := s.Q.ListZabbixServers(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// zabbixURL accepts the address of the screens and returns the one of the API.
func zabbixURL(v string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(v))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(v) > 500 {
		return "", false
	}
	path := strings.TrimRight(u.Path, "/")
	if strings.HasSuffix(path, ".php") { // index.php, zabbix.php, api_jsonrpc.php
		path = path[:strings.LastIndex(path, "/")]
	}
	return (&url.URL{Scheme: u.Scheme, Host: strings.ToLower(u.Host), Path: path + "/api_jsonrpc.php"}).String(), true
}

// saveZabbix creates or changes a server, after it answered. An empty token keeps the stored one, but
// only for the same address: another one could be a way to take the token.
func (s *Server) saveZabbix(w http.ResponseWriter, r *http.Request) {
	if !session(r).can(access.ManageOperations) {
		writeError(w, http.StatusForbidden, "sem_permissao", readOnly)
		return
	}
	var id int64
	if chi.URLParam(r, "id") != "" {
		var ok bool
		if id, ok = pathID(w, r, "id"); !ok {
			return
		}
	}
	var in struct {
		Name           string `json:"name"`
		URL            string `json:"url"`
		Token          string `json:"token"`
		AnyCertificate bool   `json:"any_certificate"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name, in.Token = strings.TrimSpace(in.Name), strings.TrimSpace(in.Token)
	address, ok := zabbixURL(in.URL)
	bad := ""
	switch n := len([]rune(in.Name)); {
	case n == 0 || n > 60:
		bad = "Dê um nome de até 60 letras para o servidor."
	case !ok:
		bad = "Informe o endereço que você abre no navegador, como https://zabbix.exemplo.com/zabbix."
	case len(in.Token) > 500:
		bad = "Confira o token."
	}
	if bad == "" && in.Token == "" {
		bad = "Informe o token da API."
		if id > 0 {
			old, err := s.Q.GetZabbixServer(r.Context(), id)
			if err == nil && old.Url == address && (old.AnyCertificate || !in.AnyCertificate) {
				in.Token, err = crypto.Decrypt(old.TokenEncrypted)
				bad = ""
			} else if err == nil {
				bad = "Ao mudar o endereço ou o certificado, informe o token de novo."
			}
			if err != nil {
				s.fail(w, r, err)
				return
			}
		}
	}
	if bad != "" {
		writeError(w, http.StatusUnprocessableEntity, "zabbix_invalido", bad)
		return
	}
	version, err := s.Zabbix.Check(r.Context(), metrics.ZabbixServer{URL: address, Token: in.Token, AnyCertificate: in.AnyCertificate})
	if err != nil {
		s.failZabbix(w, r, err)
		return
	}
	sealed, err := crypto.Encrypt(in.Token)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	action, status := "zabbix_atualizado", http.StatusOK
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		if id == 0 {
			action, status = "zabbix_criado", http.StatusCreated
			var err error
			if id, err = q.InsertZabbixServer(r.Context(), store.InsertZabbixServerParams{Name: in.Name, Url: address, TokenEncrypted: sealed, AnyCertificate: in.AnyCertificate, Version: version}); err != nil {
				return err
			}
		} else if n, err := q.UpdateZabbixServer(r.Context(), store.UpdateZabbixServerParams{ID: id, Name: in.Name, Url: address, TokenEncrypted: sealed, AnyCertificate: in.AnyCertificate, Version: version}); err != nil || n == 0 {
			if err == nil {
				err = pgx.ErrNoRows
			}
			return err
		}
		return audit.Log(r.Context(), q, actor(r), action, in.Name, nil)
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, status, map[string]any{"id": id, "version": version})
}

func (s *Server) deleteZabbix(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if !session(r).can(access.ManageOperations) {
		writeError(w, http.StatusForbidden, "sem_permissao", readOnly)
		return
	}
	name, err := s.Q.DeleteZabbixServer(r.Context(), id)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		writeError(w, http.StatusConflict, "em_uso", "Há equipamentos lidos por este Zabbix. Troque a origem deles antes.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.logged(w, r, "zabbix_apagado", name) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// hosts asks a server for its hosts. Only who can choose one sees the list.
func (s *Server) hosts(w http.ResponseWriter, r *http.Request, search string, most int) ([]metrics.ZabbixHost, bool) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return nil, false
	}
	if !session(r).can(access.ManageNodes) {
		writeError(w, http.StatusForbidden, "sem_permissao", readOnly)
		return nil, false
	}
	server, err := metrics.OpenZabbix(r.Context(), s.Q, id)
	if err != nil {
		s.fail(w, r, err)
		return nil, false
	}
	list, err := s.Zabbix.Hosts(r.Context(), server, search, most)
	if err != nil {
		s.failZabbix(w, r, err)
		return nil, false
	}
	return list, true
}

func (s *Server) zabbixHosts(w http.ResponseWriter, r *http.Request) {
	if list, ok := s.hosts(w, r, strings.TrimSpace(r.URL.Query().Get("search")), 50); ok {
		writeJSON(w, http.StatusOK, map[string]any{"items": list})
	}
}

type matchJSON struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Site   string `json:"site"`
	Host   string `json:"host_id"`
	HostAs string `json:"host_name"`
	By     string `json:"by"` // ip or name
	Source string `json:"source"`
}

// zabbixMatches finds which host each device is, by the IP or by the name. When two fit, a person decides.
func (s *Server) zabbixMatches(w http.ResponseWriter, r *http.Request) {
	list, ok := s.hosts(w, r, "", mostHosts)
	if !ok {
		return
	}
	devices, err := s.Q.ListMetricDevices(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	byIP, byName := map[string][]int{}, map[string][]int{}
	put := func(m map[string][]int, key string, i int) {
		if l := m[key]; len(l) == 0 || l[len(l)-1] != i {
			m[key] = append(l, i)
		}
	}
	for i, h := range list {
		for _, ip := range h.IPs {
			if a, err := netip.ParseAddr(ip); err == nil && !a.IsLoopback() && !a.IsUnspecified() {
				put(byIP, a.String(), i)
			}
		}
		put(byName, strings.ToLower(h.Name), i)
		put(byName, strings.ToLower(h.Host), i)
	}
	items := []matchJSON{}
	for _, d := range devices {
		m := matchJSON{ID: d.ID, Name: d.Name, Site: d.Site, By: "ip", Source: source(d.AccessID, d.ZabbixID)}
		found := []int(nil)
		if a, err := netip.ParseAddr(d.Address); err == nil {
			found = byIP[a.String()]
		}
		if len(found) != 1 {
			found, m.By = byName[strings.ToLower(d.Name)], "nome"
		}
		if len(found) != 1 {
			continue
		}
		m.Host, m.HostAs = list[found[0]].ID, list[found[0]].Name
		items = append(items, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "hosts": len(list), "devices": len(devices)})
}

func source(snmp, zabbix *int64) string {
	switch {
	case zabbix != nil:
		return "zabbix"
	case snmp != nil:
		return "snmp"
	}
	return ""
}

func (s *Server) setZabbixHosts(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Devices []struct {
			ID   int64  `json:"device_id"`
			Host string `json:"host_id"`
			Name string `json:"host_name"`
		} `json:"devices"`
	}
	if !decode(w, r, &in) {
		return
	}
	z, err := s.Q.GetZabbixServer(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := store.SetZabbixHostsParams{Server: id}
	seen := map[int64]bool{}
	for _, d := range in.Devices {
		if n, err := strconv.ParseUint(d.Host, 10, 64); err != nil || n == 0 || len([]rune(d.Name)) > 200 {
			writeError(w, http.StatusUnprocessableEntity, "sem_host", "Escolha um host do Zabbix.")
			return
		}
		if !seen[d.ID] {
			seen[d.ID] = true
			p.Devices, p.Hosts, p.Names = append(p.Devices, d.ID), append(p.Hosts, d.Host), append(p.Names, d.Name)
		}
	}
	n, err := s.Q.SetZabbixHosts(r.Context(), p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.logged(w, r, "zabbix_ligado", fmt.Sprintf("%s: %d", z.Name, n)) {
		return
	}
	s.readNow(p.Devices...)
	writeJSON(w, http.StatusOK, map[string]any{"devices": n})
}

// fromZabbix finds the host of a device.
func (s *Server) fromZabbix(w http.ResponseWriter, r *http.Request) (id, server int64, host string, ok bool) {
	if id, ok = pathID(w, r, "id"); !ok {
		return
	}
	m, err := s.Q.GetMetrics(r.Context(), id)
	if err == nil && m.ZabbixID == nil {
		err = pgx.ErrNoRows
	}
	if err != nil {
		s.fail(w, r, err)
		return 0, 0, "", false
	}
	return id, *m.ZabbixID, m.ZabbixHost, true
}

type itemJSON struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Units string     `json:"units"`
	Value *float64   `json:"value"`
	At    *time.Time `json:"read_at"`
}

func itemOut(i metrics.Item) itemJSON {
	out := itemJSON{ID: i.ID, Name: i.Name, Units: strings.TrimPrefix(i.Units, "!")}
	if v, err := strconv.ParseFloat(i.Value, 64); err == nil && !i.At.IsZero() {
		out.Value, out.At = &v, &i.At
	}
	return out
}

// listItems searches everything that Zabbix measures in the device, also what Mimic does not know.
func (s *Server) listItems(w http.ResponseWriter, r *http.Request) {
	_, server, host, ok := s.fromZabbix(w, r)
	if !ok {
		return
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if search == "" {
		writeError(w, http.StatusUnprocessableEntity, "sem_busca", "Escreva parte do nome do item.")
		return
	}
	z, err := metrics.OpenZabbix(r.Context(), s.Q, server)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := s.Zabbix.Items(r.Context(), z, host, search, 50)
	if err != nil {
		s.failZabbix(w, r, err)
		return
	}
	out := make([]itemJSON, len(list))
	for i := range list {
		out[i] = itemOut(list[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) itemHistory(w http.ResponseWriter, r *http.Request) {
	id, server, host, ok := s.fromZabbix(w, r)
	if !ok {
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	step, ok := metrics.Spans[hours]
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "periodo_invalido", "Escolha um dos períodos da tela.")
		return
	}
	charts := s.charts()
	item, err := charts.FindItem(r.Context(), server, host, chi.URLParam(r, "item"))
	if err != nil {
		s.failZabbix(w, r, err)
		return
	}
	now := time.Now()
	since := now.Add(-time.Duration(hours) * time.Hour)
	points, step, err := charts.ItemHistory(r.Context(), server, item, since, step)
	if err != nil {
		s.failZabbix(w, r, err)
		return
	}
	changes, err := s.changes(r.Context(), id, since)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": since.Unix(), "to": now.Unix(), "step": step, "series": map[string][]point{item.ID: asPoints(points)}, "changes": changes, "item": itemOut(item)})
}

func (s *Server) charts() metrics.Charts { return metrics.Charts{Q: s.Q, Zabbix: s.Zabbix} }

func (s *Server) changes(ctx context.Context, id int64, since time.Time) ([]store.ConfigChangesRow, error) {
	return s.Q.ConfigChanges(ctx, store.ConfigChangesParams{DeviceID: &id, UploadedAt: since})
}

func asPoints(points []metrics.Point) []point {
	list := make([]point, len(points))
	for i, p := range points {
		list[i] = point(p)
	}
	return list
}
