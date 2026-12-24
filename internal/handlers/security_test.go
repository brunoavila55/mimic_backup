package handlers

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"mimic/internal/access"
	"mimic/internal/middleware"
	"mimic/internal/models"
	"mimic/internal/testutil"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type testViews struct{}

func (testViews) Load() error { return nil }
func (testViews) Render(w io.Writer, _ string, _ interface{}, _ ...string) error {
	_, err := io.WriteString(w, "form")
	return err
}

func TestSnoozeRejectsSQLBeforeDatabase(t *testing.T) {
	app := fiber.New()
	h := &FormHandler{}
	app.Post("/nodes/:id/snooze", h.SnoozeNode)
	for _, id := range []string{"1 OR 1=1", "(SELECT 1)", "-1", "0", "18446744073709551616", "1;SELECT 1"} {
		resp, err := app.Test(httptest.NewRequest("POST", "/nodes/"+url.PathEscape(id)+"/snooze", nil))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Fatalf("%q: got %d", id, resp.StatusCode)
		}
	}
}

func TestSnoozeNumericControl(t *testing.T) {
	db := testutil.Database(t, &models.Node{}, &models.SystemLog{})
	node := models.Node{Name: "valid"}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	h := &FormHandler{DB: db}
	app.Post("/nodes/:id/snooze", h.SnoozeNode)
	resp, err := app.Test(httptest.NewRequest("POST", fmt.Sprintf("/nodes/%d/snooze?hours=2", node.ID), nil))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("got %d", resp.StatusCode)
	}
	db.First(&node, node.ID)
	if node.AlertSnoozeUntil == nil {
		t.Fatal("valid snooze not saved")
	}
}

func profileRequest(cookie *http.Cookie, fields map[string]string) *http.Request {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = writer.WriteField(k, v)
	}
	_ = writer.Close()
	req := httptest.NewRequest("POST", "/profile", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.AddCookie(cookie)
	return req
}

func securityApp(db *gorm.DB, store *session.Store) *fiber.App {
	app := fiber.New(fiber.Config{Views: testViews{}})
	guard, _ := NewLoginGuard(os.Getenv("TRUSTED_PROXIES"))
	api := &APIHandler{DB: db, Store: store, Guard: guard}
	forms := &FormHandler{DB: db, Store: store}
	app.Post("/login", api.Login)
	app.Post("/2fa/setup", middleware.RequireAPIAuth(store, db), api.SetupTwoFactor)
	app.Post("/2fa/enable", middleware.RequireAPIAuth(store, db), api.EnableTwoFactor)
	app.Post("/2fa/disable", middleware.RequireAPIAuth(store, db), api.DisableTwoFactor)
	app.Post("/2fa/reset/:id", middleware.RequireAPIAuth(store, db), api.ResetUserTwoFactor)
	app.Get("/api", middleware.RequireAPIAuth(store, db), api.Me)
	app.Get("/legacy", middleware.RequireAuth(store, db), func(c *fiber.Ctx) error { return c.SendStatus(200) })
	app.Post("/profile", middleware.RequireAuth(store, db), forms.SaveProfile)
	app.Post("/users/:id", middleware.RequireAuth(store, db), middleware.RequireAdmin(), forms.SaveUser)
	return app
}
func loginCookie(t *testing.T, app *fiber.App, username, password string) *http.Cookie {
	t.Helper()
	req := httptest.NewRequest("POST", "/login", strings.NewReader(fmt.Sprintf(`{"username":%q,"password":%q}`, username, password)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("login status %d", resp.StatusCode)
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "session_id" {
			return cookie
		}
	}
	t.Fatal("missing session cookie")
	return nil
}
func assertSession(t *testing.T, app *fiber.App, cookie *http.Cookie, valid bool) {
	t.Helper()
	for _, path := range []string{"/api", "/legacy"} {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(cookie)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if (resp.StatusCode == 200) != valid {
			t.Fatalf("%s status %d, valid=%v", path, resp.StatusCode, valid)
		}
	}
}
func TestPasswordResetRevokesAPIAndLegacySessions(t *testing.T) {
	for _, mode := range []string{"admin", "self"} {
		t.Run(mode, func(t *testing.T) {
			db := testutil.Database(t, &models.User{}, &models.SystemLog{})
			hash, _ := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.MinCost)
			user := models.User{Username: "viewer", Role: access.RoleViewer, Password: string(hash)}
			admin := models.User{Username: "admin", Role: access.RoleAdministrator, Password: string(hash)}
			db.Create(&user)
			db.Create(&admin)
			app := securityApp(db, session.New())
			old := loginCookie(t, app, "viewer", "old-password")
			second := loginCookie(t, app, "viewer", "old-password")
			assertSession(t, app, old, true)
			var req *http.Request
			if mode == "admin" {
				actor := loginCookie(t, app, "admin", "old-password")
				values := url.Values{"username": {"viewer"}, "role": {access.RoleViewer}, "password": {"new-password"}}
				req = httptest.NewRequest("POST", fmt.Sprintf("/users/%d", user.ID), strings.NewReader(values.Encode()))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				req.AddCookie(actor)
			} else {
				req = profileRequest(old, map[string]string{"username": "viewer", "password": "new-password"})
			}
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 302 {
				t.Fatalf("reset status %d", resp.StatusCode)
			}
			assertSession(t, app, second, false)
			if mode == "admin" {
				assertSession(t, app, old, false)
			} else {
				var renewed *http.Cookie
				for _, c := range resp.Cookies() {
					if c.Name == "session_id" {
						renewed = c
					}
				}
				if renewed == nil {
					t.Fatal("missing renewed cookie")
				}
				assertSession(t, app, renewed, true)
			}
			fresh := loginCookie(t, app, "viewer", "new-password")
			assertSession(t, app, fresh, true)
		})
	}
}

func TestProfileCannotRestoreConcurrentSecurityState(t *testing.T) {
	for _, change := range []string{"role", "password", "delete"} {
		t.Run(change, func(t *testing.T) {
			db := testutil.Database(t, &models.User{}, &models.SystemLog{})
			hash, _ := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.MinCost)
			user := models.User{Username: "operator", Role: access.RoleOperator, Password: string(hash)}
			db.Create(&user)
			app := securityApp(db, session.New())
			cookie := loginCookie(t, app, user.Username, "old-password")
			// Simulate another process committing an admin operation after profile load.
			fired := false
			if err := db.Callback().Update().Before("gorm:update").Register("test:revoke", func(tx *gorm.DB) {
				if fired || tx.Statement.Table != "users" {
					return
				}
				fired = true
				switch change {
				case "role":
					db.Exec("UPDATE users SET role = ?, session_version = session_version + 1 WHERE id = ?", access.RoleViewer, user.ID)
				case "password":
					db.Exec("UPDATE users SET password = ?, session_version = session_version + 1 WHERE id = ?", "replacement-hash", user.ID)
				case "delete":
					db.Exec("UPDATE users SET deleted_at = NOW() WHERE id = ?", user.ID)
				}
			}); err != nil {
				t.Fatal(err)
			}
			resp, err := app.Test(profileRequest(cookie, map[string]string{"username": "operator", "role": access.RoleAdministrator}))
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if !fired {
				t.Fatal("race hook not reached")
			}
			if resp.StatusCode == 302 {
				t.Fatal("stale profile accepted")
			}
			var after models.User
			db.Unscoped().First(&after, user.ID)
			if change == "role" && after.Role != access.RoleViewer {
				t.Fatal("role restored")
			}
			if change == "password" && after.Password != "replacement-hash" {
				t.Fatal("password restored")
			}
			if change == "delete" && !after.DeletedAt.Valid {
				t.Fatal("deleted account restored")
			}
		})
	}
}

func TestProfileOnlyUpdatesSelfServiceFields(t *testing.T) {
	db := testutil.Database(t, &models.User{}, &models.SystemLog{})
	hash, _ := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.MinCost)
	user := models.User{Username: "viewer", Role: access.RoleViewer, Password: string(hash)}
	db.Create(&user)
	app := securityApp(db, session.New())
	cookie := loginCookie(t, app, "viewer", "old-password")
	resp, err := app.Test(profileRequest(cookie, map[string]string{"username": "renamed", "email": "new@example.com", "role": access.RoleAdministrator, "deleted_at": ""}))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 302 {
		t.Fatalf("ordinary profile edit: %d", resp.StatusCode)
	}
	var updated models.User
	db.First(&updated, user.ID)
	if updated.Username != "renamed" || updated.Email != "new@example.com" || updated.Role != access.RoleViewer || updated.Password != string(hash) || updated.DeletedAt.Valid {
		t.Fatalf("unexpected updated profile: id=%d role=%s", updated.ID, updated.Role)
	}
	assertSession(t, app, cookie, true)
}

func TestSessionsWithoutVersionAreRejected(t *testing.T) {
	db := testutil.Database(t, &models.User{}, &models.SystemLog{})
	user := models.User{Username: "legacy", Role: access.RoleViewer}
	db.Create(&user)
	store := session.New()
	app := securityApp(db, store)
	app.Get("/old-session", func(c *fiber.Ctx) error {
		s, err := store.Get(c)
		if err != nil {
			return err
		}
		s.Set("user_id", user.ID)
		return s.Save()
	})
	resp, err := app.Test(httptest.NewRequest("GET", "/old-session", nil))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "session_id" {
			assertSession(t, app, cookie, false)
			return
		}
	}
	t.Fatal("missing old cookie")
}

func TestAdministratorSelfResetRotatesCookie(t *testing.T) {
	db := testutil.Database(t, &models.User{}, &models.SystemLog{})
	hash, _ := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.MinCost)
	user := models.User{Username: "admin", Role: access.RoleAdministrator, Password: string(hash)}
	db.Create(&user)
	app := securityApp(db, session.New())
	old := loginCookie(t, app, "admin", "old-password")
	values := url.Values{"username": {"admin"}, "role": {access.RoleAdministrator}, "password": {"new-password"}}
	req := httptest.NewRequest("POST", fmt.Sprintf("/users/%d", user.ID), strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(old)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 302 {
		t.Fatalf("reset status %d", resp.StatusCode)
	}
	var renewed *http.Cookie
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "session_id" {
			renewed = cookie
		}
	}
	if renewed == nil || renewed.Value == old.Value {
		t.Fatal("self reset reused compromised session ID")
	}
	assertSession(t, app, old, false)
	assertSession(t, app, renewed, true)
}
