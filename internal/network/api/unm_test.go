package httpapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mimic/internal/access"
	"mimic/internal/network/unm"
)

type fakeFTP struct{ serving int }

func (f *fakeFTP) Serve(*unm.Service, string) (func(), error) {
	f.serving++
	return func() { f.serving-- }, nil
}

func TestUNM(t *testing.T) {
	s := newTestServer(t)
	dir, ftp := t.TempDir(), &fakeFTP{}
	s.UNM = unm.New(s.DB, bytes.Repeat([]byte{1}, 32), dir, ftp, slog.New(slog.DiscardHandler))
	s.UNMPort = "21"
	c := newClient(t, s)
	call := func(method, path, body string, want int) string {
		t.Helper()
		r := c.do(method, "/api/"+path, body)
		if r.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body)
		}
		return r.Body.String()
	}
	on := func(allowed, public string) string {
		return `{"enabled":true,"allowed":[` + allowed + `],"public_ip":"` + public + `","keep_days":90,"max_gb":20}`
	}
	for _, bad := range []string{on(``, "192.0.2.5"), on(`"192.0.2.0/24"`, "192.0.2.5"), on(`"0.0.0.0"`, "192.0.2.5"), on(`"192.0.2.10"`, ""), on(`"192.0.2.10"`, "2001:db8::1"), strings.Replace(on(`"192.0.2.10"`, "192.0.2.5"), "90", "0", 1)} {
		call("PUT", "unm", bad, http.StatusUnprocessableEntity)
	}
	var out struct{ Password string }
	read := func(body string) string {
		t.Helper()
		out.Password = ""
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out.Password
	}
	first := read(call("PUT", "unm", on(`" 192.0.2.10 ","::ffff:192.0.2.10"`, "192.0.2.5"), http.StatusOK))
	if len(first) != 16 || ftp.serving != 1 {
		t.Fatalf("%q %d", first, ftp.serving)
	}
	if again := read(call("PUT", "unm", on(`"192.0.2.10"`, "192.0.2.5"), http.StatusOK)); again != "" {
		t.Error("the password changed alone")
	}
	sender := netip.MustParseAddr("192.0.2.10")
	second := read(call("POST", "unm/password", "", http.StatusOK))
	if s.UNM.Login(sender, unm.User, first) || !s.UNM.Login(sender, unm.User, second) {
		t.Error("the new password did not replace the old one")
	}
	if got := call("GET", "unm", "", http.StatusOK); strings.Contains(got, "hash") || strings.Contains(got, second) || !strings.Contains(got, `"allowed":["192.0.2.10"]`) || !strings.Contains(got, `"port":"21"`) {
		t.Error(got)
	}

	u, err := s.UNM.Receive(sender, "/olt/cópia \"1\".zip")
	if err != nil {
		t.Fatal(err)
	}
	content := bytes.Repeat([]byte("PK\x03\x04"), 50_000)
	_, err = u.Write(content)
	if _, _, err = u.Finish(err); err != nil {
		t.Fatal(err)
	}
	if got := call("GET", "unm/files", "", http.StatusOK); !strings.Contains(got, `"kind":"zip"`) {
		t.Error(got)
	}
	r := c.do("GET", "/api/unm/files/1/content", "")
	if r.Code != http.StatusOK || !bytes.Equal(r.Body.Bytes(), content) || !strings.HasPrefix(r.Header().Get("Content-Disposition"), "attachment;") {
		t.Errorf("%d %v", r.Code, r.Header())
	}

	for _, role := range []string{access.RoleOperator, access.RoleAuditor, access.RoleViewer} {
		c.user.Role = role
		call("GET", "unm", "", http.StatusForbidden)
		call("GET", "unm/files", "", http.StatusForbidden)
		call("GET", "unm/files/1/content", "", http.StatusForbidden)
		call("DELETE", "unm/files/1", "", http.StatusForbidden)
	}
	c.user.Role = access.RoleAdministrator

	// A damaged file says so, instead of arriving wrong.
	stored, _ := filepath.Glob(filepath.Join(dir, "*"))
	b, err := os.ReadFile(stored[0])
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)-1] ^= 1
	if err := os.WriteFile(stored[0], b, 0o600); err != nil {
		t.Fatal(err)
	}
	call("GET", "unm/files/1/content", "", http.StatusInternalServerError)
	call("DELETE", "unm/files/1", "", http.StatusNoContent)
	call("DELETE", "unm/files/1", "", http.StatusNotFound)
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Error(left)
	}
	call("PUT", "unm", strings.Replace(on(``, ""), "true", "false", 1), http.StatusOK)
	if ftp.serving != 0 || s.UNM.Allowed(sender) {
		t.Error("still on")
	}
}
