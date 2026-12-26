package handlers

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"mimic/internal/access"
	"mimic/internal/middleware"
	"mimic/internal/models"
	"mimic/internal/services/ssh"
	"mimic/internal/testutil"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"golang.org/x/crypto/bcrypt"
)

func TestAPINodeDTOExcludesSecrets(t *testing.T) {
	node := models.Node{
		Name: "edge-01", Username: "operator", Password: "NODE_SECRET",
		SSHPrivateKey: "PRIVATE_KEY_SECRET", SSHPublicFingerprint: "SHA256:SECRET_FINGERPRINT_VALUE",
		LastStatus: "error", LastError: ssh.HostKeyMismatchMessage,
		Credential:  &models.Credential{Name: "core", Password: "CREDENTIAL_SECRET"},
		AccessAgent: &models.AccessAgent{Name: "jump", Password: "AGENT_SECRET"},
	}
	dto := nodeDTO(node)
	if !dto.HostKeyChanged {
		t.Fatal("expected host_key_changed=true when last failure is host key mismatch with stored fingerprint")
	}
	payload, err := json.Marshal(dto)
	if err != nil {
		t.Fatal(err)
	}
	serialized := string(payload)
	for _, forbidden := range []string{"NODE_SECRET", "PRIVATE_KEY_SECRET", "CREDENTIAL_SECRET", "AGENT_SECRET", "SECRET_FINGERPRINT_VALUE", "password", "ssh_private_key", "fingerprint"} {
		if strings.Contains(strings.ToLower(serialized), strings.ToLower(forbidden)) {
			t.Fatalf("sensitive value or field %q leaked in %s", forbidden, serialized)
		}
	}
}

func TestAPINodeDTOHostKeyChangedStates(t *testing.T) {
	cases := []struct {
		name string
		node models.Node
		want bool
	}{
		{
			name: "host key mismatch with fingerprint",
			node: models.Node{LastStatus: "error", LastError: ssh.HostKeyMismatchMessage, SSHPublicFingerprint: "SHA256:abc"},
			want: true,
		},
		{
			name: "fingerprint already cleared",
			node: models.Node{LastStatus: "error", LastError: ssh.HostKeyMismatchMessage, SSHPublicFingerprint: ""},
			want: false,
		},
		{
			name: "wrong password error",
			node: models.Node{LastStatus: "error", LastError: "Usuário ou senha incorretos neste equipamento.", SSHPublicFingerprint: "SHA256:abc"},
			want: false,
		},
		{
			name: "last backup succeeded",
			node: models.Node{LastStatus: "success", LastError: ssh.HostKeyMismatchMessage, SSHPublicFingerprint: "SHA256:abc"},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := nodeDTO(tc.node).HostKeyChanged; got != tc.want {
				t.Fatalf("got host_key_changed=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestAPIBackupListDTOExcludesConfig(t *testing.T) {
	payload, err := json.Marshal(backupDTO(models.NodeBackup{Config: "SECRET_CONFIGURATION"}, false))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "SECRET_CONFIGURATION") || strings.Contains(string(payload), `"config"`) {
		t.Fatalf("backup config leaked in list DTO: %s", payload)
	}
}

func TestResetNodeHostKeyPermissionsAndAudit(t *testing.T) {
	db := testutil.Database(t, &models.User{}, &models.Node{}, &models.BackupRoutine{}, &models.Credential{}, &models.SystemLog{})
	hash, _ := bcrypt.GenerateFromPassword([]byte("test-pass-123"), bcrypt.MinCost)

	users := map[string]models.User{
		"viewer":   {Username: "viewer", Role: access.RoleViewer, Password: string(hash)},
		"auditor":  {Username: "auditor", Role: access.RoleAuditor, Password: string(hash)},
		"operator": {Username: "operator", Role: access.RoleOperator, Password: string(hash)},
		"admin":    {Username: "admin", Role: access.RoleAdministrator, Password: string(hash)},
	}
	for k, u := range users {
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		users[k] = u
	}

	store := session.New()
	app := fiber.New()
	api := &APIHandler{DB: db, Store: store, Guard: &LoginGuard{windows: map[string]*loginWindow{}}}
	app.Post("/login", api.Login)
	protected := app.Group("/api/v1", middleware.RequireAPIAuth(store, db))
	protected.Post("/nodes/:id/reset-host-key", middleware.RequireAPIPermission(access.ManageNodes), api.ResetNodeHostKey)

	node := models.Node{
		Name: "sw-borda-01", Vendor: "cisco", IP: "198.51.100.10", Port: 22,
		LastStatus: "error", LastError: ssh.HostKeyMismatchMessage,
		SSHPublicFingerprint: "SHA256:old-device-key",
	}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}

	// Viewer and Auditor must be rejected with 403 and fingerprint untouched.
	for _, uname := range []string{"viewer", "auditor"} {
		cookie := loginCookie(t, app, uname, "test-pass-123")
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/nodes/%d/reset-host-key", node.ID), nil)
		req.AddCookie(cookie)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != fiber.StatusForbidden {
			t.Fatalf("%s: got status %d, want 403", uname, resp.StatusCode)
		}
		var current models.Node
		db.First(&current, node.ID)
		if current.SSHPublicFingerprint != "SHA256:old-device-key" {
			t.Fatalf("%s cleared fingerprint without permission", uname)
		}
	}

	// Operator (has ManageNodes) succeeds, clears fingerprint, and writes an audit log.
	opCookie := loginCookie(t, app, "operator", "test-pass-123")
	req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/nodes/%d/reset-host-key", node.ID), nil)
	req.AddCookie(opCookie)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("operator: got status %d, want 200", resp.StatusCode)
	}
	var body struct {
		Data struct {
			Node apiNodeDTO `json:"node"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Node.HostKeyChanged {
		t.Fatal("expected host_key_changed=false after reset")
	}

	var updated models.Node
	db.First(&updated, node.ID)
	if updated.SSHPublicFingerprint != "" {
		t.Fatalf("expected fingerprint cleared, got %q", updated.SSHPublicFingerprint)
	}

	var logs []models.SystemLog
	db.Where("category = ? AND message = ?", "node", "Chave SSH do equipamento redefinida").Find(&logs)
	if len(logs) != 1 {
		t.Fatalf("expected 1 audit log for host key reset, got %d", len(logs))
	}
	if !strings.Contains(logs[0].Details, "actor=operator") || !strings.Contains(logs[0].Details, "sw-borda-01") {
		t.Fatalf("unexpected audit log details: %q", logs[0].Details)
	}
}
