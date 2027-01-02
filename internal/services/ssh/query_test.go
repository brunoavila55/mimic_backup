package ssh

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"mimic/internal/models"
	"mimic/internal/testutil"
	"mimic/pkg/crypto"
)

func TestQueryOnlyReads(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	db := testutil.Database(t, &models.Node{})
	password, err := crypto.Encrypt("x")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var commands []string
	policy := "read,!ftp,!write,!policy"
	host, port, _ := startFakeSSHServer(t, nil, func(_ string, payload []byte, ch ssh.Channel) {
		command := string(payload[4:])
		mu.Lock()
		commands = append(commands, command)
		mu.Unlock()
		switch {
		case strings.HasPrefix(command, "/user print"):
			ch.Write([]byte("0 name=mimic group=read\r\n"))
		case strings.HasPrefix(command, "/user group"):
			ch.Write([]byte("0 name=read policy=" + policy + " skin=default\r\n"))
		case strings.HasPrefix(command, "/ip route"):
			ch.Write([]byte(strings.Repeat("0 A dst-address=192.0.2.0/24\r\n", 10000)))
		case strings.HasPrefix(command, "/ip vrf"):
			ch.Write([]byte("bad command name vrf (line 1 column 5)\r\n"))
		default:
			ch.Write([]byte("ok\r\n"))
		}
		ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
	})
	node := &models.Node{Name: "rb", Vendor: "mikrotik", IP: host, Port: port, Username: "mimic", Password: password, Enabled: true}
	other := &models.Node{Name: "sw", Vendor: "huawei", IP: host, Port: port, Username: "mimic", Password: password, Enabled: true}
	for _, n := range []*models.Node{node, other} {
		if err := db.Create(n).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := &SSHService{DB: db}
	got, err := service.Query(t.Context(), int64(node.ID), []string{"/ip/address/print", "/ip route print where active", "/ip vrf print"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Text != "ok\r\n" || got[0].Command != "/ip address print" || got[0].Partial {
		t.Error(got[0])
	}
	if !got[1].Partial || len(got[1].Text) > maxQueryBytes || !strings.HasSuffix(got[1].Text, "/24\r\n") {
		t.Error("long answer", got[1].Partial, len(got[1].Text))
	}
	if !strings.Contains(got[2].Error, "bad command name") || got[2].Text != "" {
		t.Error(got[2])
	}

	var refused ErrDiagnostics
	before := len(commands)
	if _, err := service.Query(t.Context(), int64(node.ID), []string{"/ip address print", "/system reboot"}); !errors.As(err, &refused) || len(commands) != before {
		t.Error("entered with a refused command", err)
	}
	if _, err := service.Query(t.Context(), int64(other.ID), []string{"display version"}); !errors.As(err, &refused) || len(commands) != before {
		t.Error("vendor without queries", err)
	}
	policy = "read,write,!ftp,!policy" // somebody changed the user after the switch was on
	if _, err := service.Query(t.Context(), int64(node.ID), []string{"/ip address print"}); !errors.As(err, &refused) || commands[len(commands)-1] == "/ip address print" {
		t.Error("ran with a user that writes", err)
	}
}
