package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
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
)

// metricRoutes registers the SNMP accesses, which devices Mimic reads and the charts.
func (s *Server) metricRoutes(r chi.Router) {
	r.Get("/snmp", s.listAccesses)
	r.Post("/snmp", s.saveAccess)
	r.Put("/snmp/{id}", s.saveAccess)
	r.Delete("/snmp/{id}", s.deleteAccess)
	r.Get("/snmp/devices", s.listMetricDevices)
	r.Post("/snmp/{id}/devices", s.turnOnMetrics)

	r.Get("/devices/{id}/metrics", s.getMetrics)
	r.Put("/devices/{id}/metrics", s.setMetrics)
	r.Delete("/devices/{id}/metrics", s.turnOffMetrics)
	r.Get("/devices/{id}/history", s.getHistory)
}

func (s *Server) listAccesses(w http.ResponseWriter, r *http.Request) {
	items, err := s.Q.ListSNMPAccesses(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// saveAccess creates or changes an access. An empty secret keeps the one that is stored.
func (s *Server) saveAccess(w http.ResponseWriter, r *http.Request) {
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
		Name          string `json:"name"`
		V3            bool   `json:"v3"`
		Community     string `json:"community"`
		Username      string `json:"username"`
		Auth          string `json:"auth"`
		AuthSecret    string `json:"auth_secret"`
		Privacy       string `json:"privacy"`
		PrivacySecret string `json:"privacy_secret"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name, in.Username = strings.TrimSpace(in.Name), strings.TrimSpace(in.Username)
	var old metrics.Secrets
	if id > 0 {
		a, err := s.Q.GetSNMPAccess(r.Context(), id)
		if err == nil {
			old, err = metrics.OpenSecrets(a.SecretsEncrypted)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	keep := func(v, stored string) string {
		if v == "" {
			return stored
		}
		return v
	}
	secrets := metrics.Secrets{Community: keep(in.Community, old.Community)}
	if in.V3 {
		secrets = metrics.Secrets{Auth: keep(in.AuthSecret, old.Auth), Privacy: keep(in.PrivacySecret, old.Privacy)}
		if in.Privacy == "" {
			secrets.Privacy = ""
		}
	} else {
		in.Username, in.Auth, in.Privacy = "", "", ""
	}
	bad := ""
	switch n := len([]rune(in.Name)); {
	case n == 0 || n > 60:
		bad = "Dê um nome de até 60 letras para o acesso."
	case !in.V3 && (secrets.Community == "" || len(secrets.Community) > 200):
		bad = "Informe a comunidade."
	case in.V3 && (in.Username == "" || len(in.Username) > 32):
		bad = "Informe o usuário do SNMPv3, com até 32 letras."
	case in.V3 && !slices.Contains([]string{"md5", "sha", "sha256", "sha512"}, in.Auth):
		bad = "Escolha como o SNMPv3 confere a senha."
	case in.V3 && !slices.Contains([]string{"", "des", "aes", "aes256"}, in.Privacy):
		bad = "Escolha uma criptografia da lista."
	case in.V3 && (len(secrets.Auth) < 8 || in.Privacy != "" && len(secrets.Privacy) < 8 || len(secrets.Auth) > 200 || len(secrets.Privacy) > 200):
		bad = "As senhas do SNMPv3 têm pelo menos 8 letras."
	}
	if bad != "" {
		writeError(w, http.StatusUnprocessableEntity, "acesso_invalido", bad)
		return
	}
	sealed, err := secrets.Seal()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	action, status := "snmp_atualizado", http.StatusOK
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		if id == 0 {
			action, status = "snmp_criado", http.StatusCreated
			var err error
			if id, err = q.InsertSNMPAccess(r.Context(), store.InsertSNMPAccessParams{Name: in.Name, V3: in.V3, Username: in.Username, Auth: in.Auth, Privacy: in.Privacy, SecretsEncrypted: sealed}); err != nil {
				return err
			}
		} else if n, err := q.UpdateSNMPAccess(r.Context(), store.UpdateSNMPAccessParams{ID: id, Name: in.Name, V3: in.V3, Username: in.Username, Auth: in.Auth, Privacy: in.Privacy, SecretsEncrypted: sealed}); err != nil || n == 0 {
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
	writeJSON(w, status, map[string]any{"id": id})
}

func (s *Server) deleteAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if !session(r).can(access.ManageOperations) {
		writeError(w, http.StatusForbidden, "sem_permissao", readOnly)
		return
	}
	name, err := s.Q.DeleteSNMPAccess(r.Context(), id)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		writeError(w, http.StatusConflict, "em_uso", "Há equipamentos usando este acesso. Troque o acesso deles antes.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.logged(w, r, "snmp_apagado", name) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) listMetricDevices(w http.ResponseWriter, r *http.Request) {
	items, err := s.Q.ListMetricDevices(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// readNow starts the first reading. When it does not start, the next minute does it.
func (s *Server) readNow(ids ...int64) {
	if s.ReadMetrics == nil {
		return
	}
	if err := s.ReadMetrics(ids); err != nil {
		s.Log.Error("start metrics", "error", err)
	}
}

func (s *Server) turnOnMetrics(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Devices []int64 `json:"device_ids"`
	}
	if !decode(w, r, &in) {
		return
	}
	a, err := s.Q.GetSNMPAccess(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	n, err := s.Q.SetMetricsAccess(r.Context(), store.SetMetricsAccessParams{AccessID: &id, Devices: in.Devices})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.logged(w, r, "snmp_em_varios", fmt.Sprintf("%s: %d", a.Name, n)) {
		return
	}
	s.readNow(in.Devices...)
	writeJSON(w, http.StatusOK, map[string]any{"devices": n})
}

type metricsJSON struct {
	Source     string                   `json:"source"` // snmp, zabbix or nothing, when Mimic does not read the device
	AccessID   *int64                   `json:"access_id"`
	AccessName string                   `json:"access_name"`
	Address    string                   `json:"address"`
	OwnAddress string                   `json:"own_address"`
	Port       int32                    `json:"port"`
	Brand      string                   `json:"brand"`
	About      string                   `json:"about"`
	UptimeS    *int64                   `json:"uptime_s"`
	Problem    string                   `json:"problem"`
	ReadAt     *time.Time               `json:"read_at"`
	Ports      []store.DevicePortsRow   `json:"ports"`
	Sensors    []store.DeviceSensorsRow `json:"sensors"`
	Zabbix     *zabbixJSON              `json:"zabbix,omitempty"`
}

type zabbixJSON struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Host   string `json:"host_id"`
	HostAs string `json:"host_name"`
}

func (s *Server) getMetrics(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	m, err := s.Q.GetMetrics(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := metricsJSON{Source: source(m.AccessID, m.ZabbixID), AccessID: m.AccessID, AccessName: m.AccessName, Address: m.Address, OwnAddress: m.OwnAddress, Port: m.Port,
		Brand: m.Brand, About: m.About, UptimeS: m.UptimeS, Problem: m.Problem, ReadAt: m.ReadAt, Ports: []store.DevicePortsRow{}, Sensors: []store.DeviceSensorsRow{}}
	if m.ZabbixID != nil {
		out.Zabbix = &zabbixJSON{ID: *m.ZabbixID, Name: m.ZabbixServer, Host: m.ZabbixHost, HostAs: m.ZabbixName}
	}
	if out.Source != "" {
		if out.Ports, err = s.Q.DevicePorts(r.Context(), id); err == nil {
			out.Sensors, err = s.Q.DeviceSensors(r.Context(), id)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// validAddress accepts what Mimic can reach by network: an IP or a name.
func validAddress(v string) bool {
	ip, err := netip.ParseAddr(v)
	if err != nil {
		return len(v) <= 253 && hostName.MatchString(v)
	}
	return !ip.IsUnspecified() && !ip.IsMulticast()
}

func (s *Server) setMetrics(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		AccessID int64  `json:"access_id"`
		Address  string `json:"address"`
		Port     int32  `json:"port"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Address = strings.TrimSpace(in.Address)
	if in.Port == 0 {
		in.Port = 161
	}
	if in.Address != "" && !validAddress(in.Address) || in.Port < 1 || in.Port > 65535 {
		writeError(w, http.StatusUnprocessableEntity, "endereco_invalido", "Informe um IP ou um nome, como 192.0.2.10, e uma porta de 1 a 65535.")
		return
	}
	cur, err := s.Q.GetMetrics(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if in.Address == "" && cur.OwnAddress == "" {
		writeError(w, http.StatusUnprocessableEntity, "sem_endereco", metrics.ErrNoAddress.Error())
		return
	}
	a, err := s.Q.GetSNMPAccess(r.Context(), in.AccessID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusUnprocessableEntity, "sem_acesso", "Escolha um acesso SNMP.")
		return
	}
	if err == nil {
		err = s.Q.SetMetrics(r.Context(), store.SetMetricsParams{DeviceID: id, AccessID: &a.ID, Address: in.Address, Port: in.Port})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.logged(w, r, "snmp_ligado", cur.Name) {
		return
	}
	s.readNow(id)
	w.WriteHeader(http.StatusNoContent)
}

// turnOffMetrics stops the reading and forgets the charts.
func (s *Server) turnOffMetrics(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	cur, err := s.Q.GetMetrics(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		if n, err := q.DeleteMetrics(r.Context(), id); err != nil || n == 0 {
			if err == nil {
				err = pgx.ErrNoRows
			}
			return err
		}
		if err := errors.Join(q.ForgetPorts(r.Context(), id), q.ForgetSeries(r.Context(), id)); err != nil {
			return err
		}
		return audit.Log(r.Context(), q, actor(r), "snmp_desligado", cur.Name, map[string]any{"id": id})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const mostSeries = 24

// point is [unix seconds, lowest, mean, highest], so a long chart stays small.
type point metrics.Point

func (p point) MarshalJSON() ([]byte, error) {
	return json.Marshal([4]float64{float64(p.At.Unix()), float64(p.Low), float64(p.Mean), float64(p.High)})
}

// getHistory has the points of some series of a device. With step=3600, they come by hour.
func (s *Server) getHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	bad := func() {
		writeError(w, http.StatusUnprocessableEntity, "periodo_invalido", "Escolha um dos períodos da tela.")
	}
	q := r.URL.Query()
	hours, _ := strconv.Atoi(q.Get("hours"))
	step, ok := metrics.Spans[hours]
	if !ok {
		bad()
		return
	}
	if q.Get("by") == "hour" {
		step = 3600
	}
	var ids []int64
	for v := range strings.SplitSeq(q.Get("series"), ",") {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || len(ids) == mostSeries {
			bad()
			return
		}
		ids = append(ids, n)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if own, err := s.Q.OwnSeries(r.Context(), store.OwnSeriesParams{Ids: ids, Device: id}); err != nil || !own {
		if err == nil {
			err = pgx.ErrNoRows
		}
		s.fail(w, r, err)
		return
	}
	now := time.Now()
	since := now.Add(-time.Duration(hours) * time.Hour)
	points, step, err := s.charts().History(r.Context(), ids, since, step)
	if err != nil {
		s.failZabbix(w, r, err)
		return
	}
	changes, err := s.changes(r.Context(), id, since)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	series := make(map[string][]point, len(ids))
	for _, n := range ids {
		series[strconv.FormatInt(n, 10)] = asPoints(points[n])
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": since.Unix(), "to": now.Unix(), "step": step, "series": series, "changes": changes})
}
