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

func TestDiagnoseRunsOnlyTheFixedList(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	db := testutil.Database(t, &models.Node{})
	password, err := crypto.Encrypt("x")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var commands []string
	host, port, _ := startFakeSSHServer(t, nil, func(_ string, payload []byte, ch ssh.Channel) {
		command := string(payload[4:])
		mu.Lock()
		commands = append(commands, command)
		mu.Unlock()
		switch {
		case strings.HasPrefix(command, "/log"):
			ch.Write([]byte("10:00:00 system,info ok\n"))
		case strings.HasPrefix(command, "/routing bgp session"):
			ch.Write([]byte("bad command name session (line 1 column 14)\n"))
		case strings.HasPrefix(command, "/routing bgp peer"):
			ch.Write([]byte("0 E name=\"peer\"\n"))
		case strings.HasPrefix(command, "/system health"):
			ch.Write([]byte("not enough permissions (9)\n"))
		}
		ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
	})
	node := &models.Node{Name: "rb", Vendor: "mikrotik", IP: host, Port: port, Username: "mimic", Password: password, Enabled: true}
	if err := db.Create(node).Error; err != nil {
		t.Fatal(err)
	}
	service := &SSHService{DB: db}
	got, err := service.Diagnose(t.Context(), int64(node.ID), []string{"log", "bgp", "saude", "ospf", "ping"}, "192.0.2.1", "")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Text != "10:00:00 system,info ok\n" || !strings.Contains(got[1].Text, "peer") || got[1].Error != "" {
		t.Error(got)
	}
	if got[2].Error == "" || got[2].Text != "" || got[3] != (DiagnosticResult{Kind: "ospf"}) {
		t.Error(got)
	}
	if last := commands[len(commands)-1]; last != "/ping address=192.0.2.1 count=5" {
		t.Error(last)
	}
	before := len(commands)
	for _, bad := range [][3]string{{"reboot", "", ""}, {"ping", "", ""}, {"ping", "192.0.2.1; /system reboot", ""}, {"ping", "fe80::1%x", ""},
		{"trafego", "", `ether1" once; /system reboot; "`}, {"trafego", "", "$[/system reboot]"}, {"porta", "", "a\nb"}} {
		var refused ErrDiagnostics
		if _, err := service.Diagnose(t.Context(), int64(node.ID), bad[:1], bad[1], bad[2]); !errors.As(err, &refused) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if len(commands) != before {
		t.Error("entered the device with a refused query")
	}
}
