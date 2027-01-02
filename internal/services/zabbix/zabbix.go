// Package zabbix reads what a Zabbix server measures, through its API. It knows versions 6, 7 and 8, and
// has no method that writes.
package zabbix

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"mimic/internal/network/metrics"
)

const (
	mostBytes  = 64 << 20
	mostPoints = 100_000
	atOnce     = 1000 // items in one request
)

// Client talks to any number of servers. It is safe for concurrent use.
type Client struct {
	mu       sync.Mutex
	versions map[string]known
	strict   *http.Client
	loose    *http.Client
}

type known struct {
	version
	until time.Time
}

// version is major*100 + minor: 6.4 is 604.
type version struct {
	number int
	text   string
}

// New creates a Client.
func New() *Client {
	client := func(anyCertificate bool) *http.Client {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.Proxy = nil // the server is in the network of Mimic
		t.MaxIdleConnsPerHost = 10
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: anyCertificate} //nolint:gosec // a person chose it for this server
		// A redirect could take the token to another place.
		return &http.Client{Transport: t, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return &Client{versions: map[string]known{}, strict: client(false), loose: client(true)}
}

type object = map[string]any

// failure is an error that the API explained.
type failure struct {
	Message string `json:"message"`
	Data    string `json:"data"`
}

func (f failure) Error() string { return "zabbix: " + f.Message + " " + f.Data }

// post sends one request. bearer and auth are two ways to send the token.
func (c *Client) post(ctx context.Context, s metrics.ZabbixServer, method string, params object, bearer, auth string, out any) error {
	body := object{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}
	if auth != "" {
		body["auth"] = auth
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("%w: %w", metrics.ErrZabbixAddress, err)
	}
	req.Header.Set("Content-Type", "application/json-rpc")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	client := c.strict
	if s.AnyCertificate {
		client = c.loose
	}
	res, err := client.Do(req)
	if err != nil {
		var unknown x509.UnknownAuthorityError
		var name x509.HostnameError
		var invalid x509.CertificateInvalidError
		if errors.As(err, &unknown) || errors.As(err, &name) || errors.As(err, &invalid) {
			return fmt.Errorf("%w: %w", metrics.ErrZabbixCertificate, err)
		}
		return fmt.Errorf("%w: %w", metrics.ErrZabbixSilent, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 500 {
		return fmt.Errorf("%w: status %d", metrics.ErrZabbixSilent, res.StatusCode)
	}
	var answer struct {
		Version string          `json:"jsonrpc"`
		Result  json.RawMessage `json:"result"`
		Error   *failure        `json:"error"`
	}
	limited := &io.LimitedReader{R: res.Body, N: mostBytes}
	if err := json.NewDecoder(limited).Decode(&answer); err != nil || answer.Version == "" {
		if limited.N <= 0 {
			return fmt.Errorf("zabbix: %s: answer larger than %d bytes", method, mostBytes)
		}
		if ctx.Err() != nil {
			return fmt.Errorf("%w: %w", metrics.ErrZabbixSilent, ctx.Err())
		}
		return fmt.Errorf("%w: status %d", metrics.ErrZabbixAddress, res.StatusCode)
	}
	if answer.Error != nil {
		return explain(*answer.Error)
	}
	if err := json.Unmarshal(answer.Result, out); err != nil {
		return fmt.Errorf("zabbix: %s: %w", method, err)
	}
	return nil
}

func explain(f failure) error {
	text := strings.ToLower(f.Message + " " + f.Data)
	for _, c := range []struct {
		words string
		err   error
	}{
		{"no permissions to call", metrics.ErrZabbixRole}, {"api access", metrics.ErrZabbixRole},
		{"not authori", metrics.ErrZabbixToken}, {"token expired", metrics.ErrZabbixToken}, {"session terminated", metrics.ErrZabbixToken},
		{"incorrect api token", metrics.ErrZabbixToken}, {"api token", metrics.ErrZabbixToken},
	} {
		if strings.Contains(text, c.words) {
			return fmt.Errorf("%w: %w", c.err, f)
		}
	}
	return f
}

func parse(text string) version {
	major, rest, _ := strings.Cut(text, ".")
	minor, _, _ := strings.Cut(rest, ".")
	a, _ := strconv.Atoi(major)
	b, _ := strconv.Atoi(minor)
	return version{a*100 + b, text}
}

// ask learns the version before the first use, and again once in a while, because servers are updated.
func (c *Client) ask(ctx context.Context, s metrics.ZabbixServer) (version, error) {
	c.mu.Lock()
	k := c.versions[s.URL]
	c.mu.Unlock()
	if time.Now().Before(k.until) {
		return k.version, nil
	}
	var text string
	if err := c.post(ctx, s, "apiinfo.version", object{}, "", "", &text); err != nil {
		return version{}, err
	}
	v := parse(text)
	if v.number < 600 || v.number >= 900 {
		return v, fmt.Errorf("%w: %s", metrics.ErrZabbixVersion, text)
	}
	c.mu.Lock()
	c.versions[s.URL] = known{v, time.Now().Add(10 * time.Minute)}
	c.mu.Unlock()
	return v, nil
}

// get calls one of the methods that read. Each version takes the token in its own way.
func (c *Client) get(ctx context.Context, s metrics.ZabbixServer, method string, params object, out any) error {
	v, err := c.ask(ctx, s)
	if err != nil {
		return err
	}
	if v.number < 604 {
		return c.post(ctx, s, method, params, "", s.Token, out)
	}
	err = c.post(ctx, s, method, params, s.Token, "", out)
	if errors.Is(err, metrics.ErrZabbixToken) && v.number < 702 {
		// Some web servers drop the header. Until 7.0 the other way still works.
		return c.post(ctx, s, method, params, "", s.Token, out)
	}
	return err
}

// Check returns the version, after it used the token.
func (c *Client) Check(ctx context.Context, s metrics.ZabbixServer) (string, error) {
	c.mu.Lock()
	delete(c.versions, s.URL)
	c.mu.Unlock()
	v, err := c.ask(ctx, s)
	if err != nil {
		return "", err
	}
	var hosts []struct{}
	if err := c.get(ctx, s, "host.get", object{"output": []string{"hostid"}, "limit": 1}, &hosts); err != nil {
		return "", err
	}
	return v.text, nil
}

// Hosts lists the monitored hosts. search looks at the names, and everything comes when it is empty.
func (c *Client) Hosts(ctx context.Context, s metrics.ZabbixServer, search string, most int) ([]metrics.ZabbixHost, error) {
	p := object{"output": []string{"hostid", "host", "name"}, "selectInterfaces": []string{"ip"}, "monitored_hosts": true, "sortfield": "name", "limit": most}
	if search != "" {
		p["search"], p["searchByAny"] = object{"name": search, "host": search}, true
	}
	var rows []struct {
		ID         string `json:"hostid"`
		Host       string `json:"host"`
		Name       string `json:"name"`
		Interfaces []struct {
			IP string `json:"ip"`
		} `json:"interfaces"`
	}
	if err := c.get(ctx, s, "host.get", p, &rows); err != nil {
		return nil, err
	}
	out := make([]metrics.ZabbixHost, len(rows))
	for i, r := range rows {
		out[i] = metrics.ZabbixHost{ID: r.ID, Name: r.Name, Host: r.Host, IPs: []string{}}
		for _, f := range r.Interfaces {
			if f.IP != "" {
				out[i].IPs = append(out[i].IPs, f.IP)
			}
		}
	}
	return out, nil
}

type itemRow struct {
	ID    string `json:"itemid"`
	Host  string `json:"hostid"`
	Name  string `json:"name"`
	Key   string `json:"key_"`
	Units string `json:"units"`
	Type  string `json:"value_type"`
	Value string `json:"lastvalue"`
	Clock string `json:"lastclock"`
	Tags  []struct {
		Tag   string `json:"tag"`
		Value string `json:"value"`
	} `json:"tags"`
}

var itemFields = []string{"itemid", "hostid", "name", "key_", "units", "value_type", "lastvalue", "lastclock"}

func items(rows []itemRow) []metrics.Item {
	out := make([]metrics.Item, len(rows))
	for i, r := range rows {
		kind, _ := strconv.Atoi(r.Type)
		out[i] = metrics.Item{ID: r.ID, Host: r.Host, Name: r.Name, Key: r.Key, Units: r.Units, Type: kind, Value: r.Value, Tags: map[string]string{}}
		if at, _ := strconv.ParseInt(r.Clock, 10, 64); at > 0 {
			out[i].At = time.Unix(at, 0)
		}
		for _, t := range r.Tags {
			out[i].Tags[t.Tag] = t.Value
		}
	}
	return out
}

// Items lists the active items of a host that are numbers or short texts.
func (c *Client) Items(ctx context.Context, s metrics.ZabbixServer, host, search string, most int) ([]metrics.Item, error) {
	p := object{"output": itemFields, "hostids": []string{host}, "selectTags": []string{"tag", "value"}, "monitored": true, "limit": most}
	if search == "" {
		// The long texts can be a whole SNMP walk.
		p["filter"] = object{"value_type": []int{0, 1, 3}}
	} else {
		p["filter"], p["sortfield"] = object{"value_type": []int{0, 3}}, "name"
		p["search"], p["searchByAny"] = object{"name": search, "key_": search}, true
	}
	var rows []itemRow
	if err := c.get(ctx, s, "item.get", p, &rows); err != nil {
		return nil, err
	}
	return items(rows), nil
}

// Last gets the last value of each item.
func (c *Client) Last(ctx context.Context, s metrics.ZabbixServer, ids []string) ([]metrics.Item, error) {
	var out []metrics.Item
	for len(ids) > 0 {
		n := min(atOnce, len(ids))
		var rows []itemRow
		if err := c.get(ctx, s, "item.get", object{"output": itemFields, "itemids": ids[:n]}, &rows); err != nil {
			return nil, err
		}
		out, ids = append(out, items(rows)...), ids[n:]
	}
	return out, nil
}

// History gets every value since a moment, in order.
func (c *Client) History(ctx context.Context, s metrics.ZabbixServer, ids []string, kind int, since time.Time) (map[string][]metrics.Point, bool, error) {
	var rows []struct {
		ID    string `json:"itemid"`
		Clock string `json:"clock"`
		Value string `json:"value"`
	}
	p := object{"output": []string{"itemid", "clock", "value"}, "itemids": ids, "history": kind, "time_from": since.Unix(), "sortfield": "clock", "sortorder": "ASC", "limit": mostPoints}
	if err := c.get(ctx, s, "history.get", p, &rows); err != nil {
		return nil, false, err
	}
	out := map[string][]metrics.Point{}
	for _, r := range rows {
		v, err := strconv.ParseFloat(r.Value, 32)
		at, err2 := strconv.ParseInt(r.Clock, 10, 64)
		if err != nil || err2 != nil {
			continue
		}
		f := float32(v)
		out[r.ID] = append(out[r.ID], metrics.Point{At: time.Unix(at, 0), Low: f, Mean: f, High: f})
	}
	return out, len(rows) < mostPoints, nil
}

// Trends gets the sums that Zabbix keeps by hour.
func (c *Client) Trends(ctx context.Context, s metrics.ZabbixServer, ids []string, since time.Time) (map[string][]metrics.Point, error) {
	out := map[string][]metrics.Point{}
	for _, id := range ids { // a year of one item is 8760 rows
		var rows []struct {
			Clock string `json:"clock"`
			Low   string `json:"value_min"`
			Mean  string `json:"value_avg"`
			High  string `json:"value_max"`
		}
		p := object{"output": []string{"clock", "value_min", "value_avg", "value_max"}, "itemids": []string{id}, "time_from": since.Unix(), "limit": 10_000}
		if err := c.get(ctx, s, "trend.get", p, &rows); err != nil {
			return nil, err
		}
		list := make([]metrics.Point, 0, len(rows))
		for _, r := range rows {
			at, err := strconv.ParseInt(r.Clock, 10, 64)
			low, err1 := strconv.ParseFloat(r.Low, 32)
			mean, err2 := strconv.ParseFloat(r.Mean, 32)
			high, err3 := strconv.ParseFloat(r.High, 32)
			if errors.Join(err, err1, err2, err3) == nil {
				list = append(list, metrics.Point{At: time.Unix(at, 0), Low: float32(low), Mean: float32(mean), High: float32(high)})
			}
		}
		// It comes in the order of the database, which nobody promises.
		slices.SortFunc(list, func(a, b metrics.Point) int { return a.At.Compare(b.At) })
		if len(list) > 0 {
			out[id] = list
		}
	}
	return out, nil
}
