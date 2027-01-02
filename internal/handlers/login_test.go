package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mimic/internal/access"
	"mimic/internal/models"
	"mimic/internal/testutil"
	"mimic/pkg/totp"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"golang.org/x/crypto/bcrypt"
)

func TestLoginAddressOnlyTrustsTheProxy(t *testing.T) {
	// Requests of app.Test come from 0.0.0.0.
	for _, tc := range []struct{ proxies, header, want string }{
		{"", "198.51.100.7", "0.0.0.0"},
		{"10.0.0.0/8", "198.51.100.7", "0.0.0.0"},
		{"0.0.0.0/32", "198.51.100.7", "198.51.100.7"},
		{"0.0.0.0/32", "192.0.2.1, 198.51.100.7", "198.51.100.7"},
		{"0.0.0.0/32", "2001:db8:1:2:3::9", "2001:db8:1:2::/64"},
		{"0.0.0.0/32", "invented", "0.0.0.0"},
		{"0.0.0.0/32", "", "0.0.0.0"},
	} {
		g, err := NewLoginGuard(tc.proxies)
		if err != nil {
			t.Fatal(err)
		}
		app := fiber.New()
		app.Get("/", func(c *fiber.Ctx) error { return c.SendString(g.Address(c)) })
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Forwarded-For", tc.header)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]byte, 100)
		n, _ := resp.Body.Read(got)
		resp.Body.Close()
		if string(got[:n]) != tc.want {
			t.Errorf("%+v: got %s", tc, got[:n])
		}
	}
	if _, err := NewLoginGuard("traefik"); err == nil {
		t.Error("invalid network accepted")
	}
}

type loginClient struct {
	t   *testing.T
	app *fiber.App
}

func (l loginClient) post(path, address string, cookie *http.Cookie, body map[string]string) (int, map[string]any, *http.Cookie) {
	l.t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", address)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := l.app.Test(req, -1)
	if err != nil {
		l.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	for _, c := range resp.Cookies() {
		if c.Name == "session_id" {
			cookie = c
		}
	}
	return resp.StatusCode, out, cookie
}

func (l loginClient) want(status int, code, path, address string, cookie *http.Cookie, body map[string]string) {
	l.t.Helper()
	got, out, _ := l.post(path, address, cookie, body)
	failure, _ := out["error"].(map[string]any)
	if got != status || (code != "" && failure["code"] != code) {
		l.t.Fatalf("%s: got %d %v, want %d %s", path, got, out, status, code)
	}
}

func TestLoginLimitAndTwoFactor(t *testing.T) {
	t.Setenv("SECRET_KEY", strings.Repeat("k", 32))
	t.Setenv("TRUSTED_PROXIES", "0.0.0.0/32")
	db := testutil.Database(t, &models.User{}, &models.SystemLog{})
	hash, _ := bcrypt.GenerateFromPassword([]byte("right-password"), bcrypt.MinCost)
	ana := models.User{Username: "ana", Password: string(hash), Role: access.RoleViewer}
	boss := models.User{Username: "boss", Password: string(hash), Role: access.RoleAdministrator}
	if err := db.Create(&ana).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&boss).Error; err != nil {
		t.Fatal(err)
	}
	app := securityApp(db, session.New())
	l := loginClient{t, app}
	right := map[string]string{"username": "ana", "password": "right-password"}
	with := func(code string) map[string]string {
		return map[string]string{"username": "ana", "password": "right-password", "code": code}
	}

	// Failing on purpose only blocks the address that failed.
	for range wrongPasswords {
		l.want(401, "invalid_credentials", "/login", "198.51.100.1", nil, map[string]string{"username": "ANA", "password": "wrong"})
	}
	l.want(429, "rate_limited", "/login", "198.51.100.1", nil, right)
	l.want(200, "", "/login", "198.51.100.2", nil, right)
	for i := range loginsPerMinute {
		l.want(401, "", "/login", "198.51.100.3", nil, map[string]string{"username": fmt.Sprint("nobody", i), "password": "x"})
	}
	l.want(429, "rate_limited", "/login", "198.51.100.3", nil, right)

	// Turning on needs the password and proof that the app has the secret.
	_, _, other := l.post("/login", "198.51.100.4", nil, right)
	_, _, cookie := l.post("/login", "198.51.100.4", nil, right)
	l.want(422, "invalid_password", "/2fa/setup", "", cookie, map[string]string{"password": "wrong"})
	l.want(409, "not_started", "/2fa/enable", "", cookie, map[string]string{"code": "000000"})
	status, out, _ := l.post("/2fa/setup", "", cookie, map[string]string{"password": "right-password"})
	if status != 200 {
		t.Fatalf("setup: %d %v", status, out)
	}
	secret := out["data"].(map[string]any)["secret"].(string)
	db.First(&ana, ana.ID)
	if ana.TOTPSecret == "" || strings.Contains(ana.TOTPSecret, secret) || ana.TOTPEnabled {
		t.Fatal("the secret must be encrypted and not count yet")
	}
	l.want(200, "", "/login", "198.51.100.5", nil, right)
	l.want(422, "invalid_code", "/2fa/enable", "", cookie, map[string]string{"code": "1"})
	code := func(offset int) string {
		now := time.Now() // fixed, so the search may cross into the next 30 seconds
		for n := range 1_000_000 {
			c := fmt.Sprintf("%06d", n)
			if step, ok := totp.Verify(secret, c, now); ok && step == now.Unix()/30+int64(offset) {
				return c
			}
		}
		t.Fatal("no code")
		return ""
	}
	first := code(0)
	status, out, _ = l.post("/2fa/enable", "", cookie, map[string]string{"code": first})
	if status != 200 {
		t.Fatalf("enable: %d %v", status, out)
	}
	recovery := out["data"].(map[string]any)["recovery_codes"].([]any)
	if len(recovery) != recoveryCodeCount {
		t.Fatalf("got %d recovery codes", len(recovery))
	}
	assertSession(t, app, cookie, true)
	assertSession(t, app, other, false)

	// No session without the code, and each code works once.
	status, out, half := l.post("/login", "198.51.100.6", nil, right)
	if status != 401 || half != nil || out["error"].(map[string]any)["code"] != "code_required" {
		t.Fatalf("password alone: %d %v %v", status, out, half)
	}
	l.want(401, "invalid_code", "/login", "198.51.100.6", nil, with(first))
	next := code(1)
	l.want(200, "", "/login", "198.51.100.6", nil, with(next[:3]+" "+next[3:]))
	l.want(401, "invalid_code", "/login", "198.51.100.6", nil, with(next))
	l.want(200, "", "/login", "198.51.100.6", nil, with(strings.ToLower(recovery[0].(string))))
	l.want(401, "invalid_code", "/login", "198.51.100.6", nil, with(recovery[0].(string)))
	db.First(&ana, ana.ID)
	if strings.Count(ana.RecoveryCodes, ",") != recoveryCodeCount-2 || strings.Contains(ana.RecoveryCodes, cleanCode(recovery[1].(string))) {
		t.Fatal("recovery codes must be hashed and removed after use")
	}

	// Wrong codes are limited by account, from any address.
	for i := range wrongCodes - 1 {
		l.want(401, "invalid_code", "/login", fmt.Sprintf("203.0.113.%d", i+1), nil, with("bad"))
	}
	l.want(429, "rate_limited", "/login", "203.0.113.200", nil, with(recovery[1].(string)))
	l.want(429, "rate_limited", "/2fa/disable", "", cookie, map[string]string{"password": "right-password", "code": recovery[1].(string)})

	// Saving the user form keeps the verification; an administrator can turn it off.
	_, _, admin := l.post("/login", "198.51.100.8", nil, map[string]string{"username": "boss", "password": "right-password"})
	req := httptest.NewRequest("POST", fmt.Sprintf("/users/%d", ana.ID), strings.NewReader("username=ana&role=Viewer"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(admin)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	db.First(&ana, ana.ID)
	if resp.StatusCode != 302 || !ana.TOTPEnabled || ana.TOTPSecret == "" {
		t.Fatalf("user form: %d %+v", resp.StatusCode, ana.TOTPEnabled)
	}
	l.want(409, "own_account", fmt.Sprintf("/2fa/reset/%d", boss.ID), "", admin, nil)
	l.want(200, "", fmt.Sprintf("/2fa/reset/%d", ana.ID), "", admin, nil)
	l.want(200, "", "/login", "198.51.100.9", nil, right)
	assertSession(t, app, cookie, false)
}
