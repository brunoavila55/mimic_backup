// Package zabbixtest has a Zabbix API for the tests.
package zabbixtest

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Host of the server.
type Host struct {
	ID, Host, Name, IP string
	Items              []Item
}

// Item of a host. History and Trends are [clock, value] and [clock, low, mean, high].
type Item struct {
	ID, Name, Key, Units, Type, Value string
	Clock                             int64
	Tags                              map[string]string
	History                           func(since int64) [][2]float64
	Trends                            func(since int64) [][4]float64
}

// Server answers as the version that it says it is.
type Server struct {
	Version    string
	Token      string
	DropHeader bool // as some web servers do
	NoAPI      bool // the role of the user
	Hosts      []Host

	mu    sync.Mutex
	Calls []string
}

func (s *Server) number() int {
	p := strings.Split(s.Version, ".")
	a, _ := strconv.Atoi(p[0])
	b, _ := strconv.Atoi(p[1])
	return a*100 + b
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/api_jsonrpc.php") {
		_, _ = w.Write([]byte("<html>"))
		return
	}
	var in struct {
		Method string          `json:"method"`
		Auth   *string         `json:"auth"`
		Params json.RawMessage `json:"params"`
	}
	answer := func(result any, problem string) {
		out := map[string]any{"jsonrpc": "2.0", "id": 1}
		if problem != "" {
			out["error"] = map[string]any{"code": -32602, "message": "Invalid params.", "data": problem}
		} else {
			out["result"] = result
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		answer(nil, err.Error())
		return
	}
	s.mu.Lock()
	s.Calls = append(s.Calls, in.Method)
	s.mu.Unlock()
	if in.Method == "apiinfo.version" {
		if in.Auth != nil || r.Header.Get("Authorization") != "" {
			answer(nil, "The \"apiinfo.version\" method must be called without authorization.")
			return
		}
		answer(s.Version, "")
		return
	}
	token := ""
	if in.Auth != nil {
		token = *in.Auth
	}
	if s.number() >= 702 && in.Auth != nil {
		answer(nil, `Invalid parameter "/": unexpected parameter "auth".`)
		return
	}
	if h := r.Header.Get("Authorization"); s.number() >= 604 && !s.DropHeader && h != "" {
		token = strings.TrimPrefix(h, "Bearer ")
	}
	if token != s.Token {
		answer(nil, "Not authorized.")
		return
	}
	if s.NoAPI {
		answer(nil, `No permissions to call "`+in.Method+`".`)
		return
	}
	var p struct {
		Hosts     []string          `json:"hostids"`
		Items     []string          `json:"itemids"`
		Search    map[string]string `json:"search"`
		Limit     int               `json:"limit"`
		From      int64             `json:"time_from"`
		History   int               `json:"history"`
		SortField any               `json:"sortfield"`
		Groups    any               `json:"selectGroups"`
		Filter    struct {
			Types []int `json:"value_type"`
		} `json:"filter"`
	}
	if err := json.Unmarshal(in.Params, &p); err != nil {
		answer(nil, err.Error())
		return
	}
	found := func(names ...string) bool {
		if len(p.Search) == 0 {
			return true
		}
		for _, word := range p.Search {
			for _, n := range names {
				if strings.Contains(strings.ToLower(n), strings.ToLower(word)) {
					return true
				}
			}
		}
		return false
	}
	out := []map[string]any{}
	add := func(row map[string]any) {
		if p.Limit == 0 || len(out) < p.Limit {
			out = append(out, row)
		}
	}
	if in.Method == "host.get" {
		for _, h := range s.Hosts {
			if found(h.Host, h.Name) {
				add(map[string]any{"hostid": h.ID, "host": h.Host, "name": h.Name, "interfaces": []map[string]string{{"ip": h.IP}}})
			}
		}
		answer(out, "")
		return
	}
	if in.Method == "trend.get" && s.number() >= 800 && p.SortField != nil {
		answer(nil, `Invalid parameter "/": unexpected parameter "sortfield".`)
		return
	}
	text := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	for _, h := range s.Hosts {
		if p.Hosts != nil && !slices.Contains(p.Hosts, h.ID) {
			continue
		}
		for _, i := range h.Items {
			if p.Items != nil && !slices.Contains(p.Items, i.ID) {
				continue
			}
			kind, _ := strconv.Atoi(i.Type)
			switch in.Method {
			case "item.get":
				if !found(i.Name, i.Key) || p.Filter.Types != nil && !slices.Contains(p.Filter.Types, kind) {
					continue
				}
				tags := []map[string]string{}
				for k, v := range i.Tags {
					tags = append(tags, map[string]string{"tag": k, "value": v})
				}
				add(map[string]any{"itemid": i.ID, "hostid": h.ID, "name": i.Name, "key_": i.Key, "units": i.Units, "value_type": i.Type, "lastvalue": i.Value, "lastclock": strconv.FormatInt(i.Clock, 10), "tags": tags})
			case "history.get":
				if i.History == nil || kind != p.History {
					continue
				}
				for _, v := range i.History(p.From) {
					add(map[string]any{"itemid": i.ID, "clock": text(v[0]), "value": text(v[1])})
				}
			case "trend.get":
				if i.Trends == nil {
					continue
				}
				for _, v := range i.Trends(p.From) {
					add(map[string]any{"itemid": i.ID, "clock": text(v[0]), "value_min": text(v[1]), "value_avg": text(v[2]), "value_max": text(v[3])})
				}
			default:
				answer(nil, "Incorrect API method.")
				return
			}
		}
	}
	answer(out, "")
}
