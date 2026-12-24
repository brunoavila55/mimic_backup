package ssh

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"mimic/internal/models"
	"mimic/internal/testutil"
	"mimic/pkg/crypto"
	"mimic/pkg/sshclient"

	"golang.org/x/crypto/ssh"
)

func TestRemoteOutputLimits(t *testing.T) {
	for _, payload := range []string{strings.Repeat("x", maxConfigBytes+1), strings.Repeat("x\n", 20000)} {
		var output limitedBuffer
		if _, err := output.Write([]byte("safe\n")); err != nil {
			t.Fatal(err)
		}
		if _, err := output.Write([]byte(payload)); err == nil {
			t.Fatal("unbounded remote output accepted")
		}
		if output.String() != "safe\n" {
			t.Fatal("partial oversized input was retained")
		}
	}
}

func TestCombinedOutputConcurrentWrites(t *testing.T) {
	var output limitedBuffer
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				if _, err := output.Write([]byte("data\n")); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if output.Len() != 1000 {
		t.Fatalf("lost stdout/stderr: %d", output.Len())
	}
}

func TestStreamCopyCannotBypassOutputLimit(t *testing.T) {
	var output limitedBuffer
	// A reader without WriterTo exercises io.Copy's destination ReaderFrom path.
	_, err := io.Copy(&output, struct{ io.Reader }{bytes.NewReader(bytes.Repeat([]byte("x"), maxConfigBytes+1))})
	if err == nil || output.Len() > maxConfigBytes {
		t.Fatal("stream copy bypassed output limit")
	}
}

func TestRemoteCommandsRespectLimitsAndKeepNormalOutput(t *testing.T) {
	for _, mode := range []string{"normal", "silent", "stream", "oversized"} {
		t.Run(mode, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			_, key, _ := ed25519.GenerateKey(rand.Reader)
			signer, _ := ssh.NewSignerFromKey(key)
			serverConfig := &ssh.ServerConfig{NoClientAuth: true}
			serverConfig.AddHostKey(signer)
			go func() {
				raw, err := listener.Accept()
				if err != nil {
					return
				}
				defer raw.Close()
				conn, channels, requests, err := ssh.NewServerConn(raw, serverConfig)
				if err != nil {
					return
				}
				defer conn.Close()
				go ssh.DiscardRequests(requests)
				for incoming := range channels {
					channel, requests, err := incoming.Accept()
					if err != nil {
						return
					}
					go func() {
						defer channel.Close()
						for request := range requests {
							request.Reply(true, nil)
							if request.Type != "shell" && request.Type != "exec" {
								continue
							}
							switch mode {
							case "normal":
								channel.Write([]byte("hello\n"))
								channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
								return
							case "oversized":
								channel.Write(bytes.Repeat([]byte("x"), maxConfigBytes+1))
								channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
								return
							case "stream":
								for {
									if _, err := channel.Write([]byte("x")); err != nil {
										return
									}
									time.Sleep(time.Millisecond)
								}
							}
						}
					}()
				}
			}()
			client, err := sshclient.Dial(listener.Addr().String(), &ssh.ClientConfig{User: "test", HostKeyCallback: ssh.InsecureIgnoreHostKey()}, 500*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			service := &SSHService{}
			start := time.Now()
			var output string
			if mode == "silent" || mode == "stream" {
				output, err = service.RunInteractiveCommand(client, nil, "test")
			} else {
				output, err = service.RunExecCommand(client, nil, "test")
			}
			if mode == "normal" {
				if err != nil || output != "hello\n" {
					t.Fatalf("ordinary output lost: %q %v", output, err)
				}
			} else if err == nil {
				t.Fatalf("%s remote command accepted", mode)
			}
			if time.Since(start) > 2*time.Second {
				t.Fatal("command exceeded absolute lifetime")
			}
		})
	}
}

func startFakeSSHServer(t *testing.T, serverConfig *ssh.ServerConfig, handleChannel func(reqType string, payload []byte, ch ssh.Channel)) (string, int, ssh.Signer) {
	t.Helper()
	if serverConfig == nil {
		serverConfig = &ssh.ServerConfig{NoClientAuth: true}
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	serverConfig.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })

	go func() {
		for {
			raw, err := listener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				conn, channels, requests, err := ssh.NewServerConn(c, serverConfig)
				if err != nil {
					return
				}
				defer conn.Close()
				go ssh.DiscardRequests(requests)
				for incoming := range channels {
					ch, reqs, err := incoming.Accept()
					if err != nil {
						return
					}
					go func(channel ssh.Channel, chReqs <-chan *ssh.Request) {
						defer channel.Close()
						for req := range chReqs {
							if req.WantReply {
								req.Reply(true, nil)
							}
							if req.Type == "shell" || req.Type == "exec" {
								if handleChannel != nil {
									handleChannel(req.Type, req.Payload, channel)
								}
								return
							}
						}
					}(ch, reqs)
				}
			}(raw)
		}
	}()

	tcpAddr := listener.Addr().(*net.TCPAddr)
	return tcpAddr.IP.String(), tcpAddr.Port, signer
}

func dialFakeSSH(t *testing.T, addr string, budget time.Duration) *ssh.Client {
	t.Helper()
	client, err := sshclient.Dial(addr, &ssh.ClientConfig{
		User:            "backup",
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}, budget)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return client
}

func fastTestService() *SSHService {
	return &SSHService{
		ConnectBudget:  10 * time.Second,
		CommandTimeout: 5 * time.Second,
		PromptTimeout:  400 * time.Millisecond,
		PromptSettle:   30 * time.Millisecond,
		MarkerGrace:    120 * time.Millisecond,
	}
}

func TestSlowCiscoDevicePauseLongerThanOldIdleWindow(t *testing.T) {
	t.Parallel()
	// Pauses 2.2s after "Building configuration..." which is longer than the old
	// 2s idle cutoff that used to save a 93-byte truncated backup as success.
	ip, port, _ := startFakeSSHServer(t, nil, func(reqType string, _ []byte, ch ssh.Channel) {
		ch.Write([]byte("R1-CORE#"))
		scanner := bufio.NewScanner(ch)
		for scanner.Scan() {
			cmd := strings.TrimSpace(scanner.Text())
			switch cmd {
			case "terminal length 0":
				ch.Write([]byte("\r\nR1-CORE#"))
			case "show running-config":
				ch.Write([]byte("show running-config\r\nBuilding configuration...\r\n"))
				time.Sleep(2200 * time.Millisecond)
				ch.Write([]byte("Current configuration : 320 bytes\r\n!\r\nversion 15.2\r\nhostname R1-CORE\r\ninterface GigabitEthernet0/0\r\n ip address 192.0.2.1 255.255.255.0\r\n!\r\nend\r\nR1-CORE#"))
				time.Sleep(200 * time.Millisecond)
				return
			}
		}
	})

	client := dialFakeSSH(t, net.JoinHostPort(ip, itoa(port)), 10*time.Second)
	svc := fastTestService()
	out, err := svc.runInteractiveCommand(client, []string{"terminal length 0"}, "show running-config", []string{"end"})
	if err != nil {
		t.Fatalf("expected full backup after slow pause, got error: %v", err)
	}
	for _, want := range []string{"Building configuration...", "hostname R1-CORE", "192.0.2.1", "end"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q: %q", want, out)
		}
	}
	if strings.Contains(out, "terminal length 0") || strings.Contains(out, "R1-CORE#") {
		t.Fatalf("interactive framing leaked into command output: %q", out)
	}
}

func TestInteractiveOutputThatNeverCompletesReturnsError(t *testing.T) {
	t.Parallel()
	ip, port, _ := startFakeSSHServer(t, nil, func(_ string, _ []byte, ch ssh.Channel) {
		ch.Write([]byte("R1#"))
		scanner := bufio.NewScanner(ch)
		for scanner.Scan() {
			cmd := strings.TrimSpace(scanner.Text())
			if cmd == "terminal length 0" {
				ch.Write([]byte("\r\nR1#"))
			} else if cmd == "show running-config" {
				ch.Write([]byte("Building configuration...\r\n"))
				// Stall indefinitely without prompt or end marker.
				time.Sleep(2 * time.Second)
				return
			}
		}
	})

	client := dialFakeSSH(t, net.JoinHostPort(ip, itoa(port)), 5*time.Second)
	svc := fastTestService()
	svc.CommandTimeout = 250 * time.Millisecond
	out, err := svc.runInteractiveCommand(client, []string{"terminal length 0"}, "show running-config", []string{"end"})
	if err == nil {
		t.Fatalf("expected timeout error for incomplete output, got success: %q", out)
	}
	if !errors.Is(err, ErrCommandTimeout) {
		t.Fatalf("expected ErrCommandTimeout, got: %v", err)
	}
	if !strings.Contains(err.Error(), "configuração") {
		t.Fatalf("expected Portuguese error message, got: %q", err.Error())
	}
}

func TestInteractiveSessionClosedPrematurelyReturnsError(t *testing.T) {
	t.Parallel()
	ip, port, _ := startFakeSSHServer(t, nil, func(_ string, _ []byte, ch ssh.Channel) {
		ch.Write([]byte("R1#"))
		scanner := bufio.NewScanner(ch)
		for scanner.Scan() {
			cmd := strings.TrimSpace(scanner.Text())
			if cmd == "show running-config" {
				ch.Write([]byte("Building configuration...\r\nhostname R1\r\n"))
				// Close channel before prompt or end marker is sent.
				ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
				return
			}
		}
	})

	client := dialFakeSSH(t, net.JoinHostPort(ip, itoa(port)), 5*time.Second)
	svc := fastTestService()
	out, err := svc.runInteractiveCommand(client, nil, "show running-config", []string{"end"})
	if err == nil {
		t.Fatalf("expected error on premature close, got success: %q", out)
	}
	if !errors.Is(err, ErrSessionClosedEarly) {
		t.Fatalf("expected ErrSessionClosedEarly, got: %v", err)
	}
}

func TestInteractiveNXOSWithoutEndMarkerAndSplitPrompt(t *testing.T) {
	t.Parallel()
	ip, port, _ := startFakeSSHServer(t, nil, func(_ string, _ []byte, ch ssh.Channel) {
		ch.Write([]byte("N9K-EDGE-01# "))
		scanner := bufio.NewScanner(ch)
		for scanner.Scan() {
			cmd := strings.TrimSpace(scanner.Text())
			switch cmd {
			case "terminal length 0":
				ch.Write([]byte("terminal length 0\r\nN9K-EDGE-01# "))
			case "show running-config":
				// Prompt echo + config with NO "end" marker + split final prompt.
				ch.Write([]byte("N9K-EDGE-01# show running-config\r\n"))
				ch.Write([]byte("!Command: show running-config\r\nversion 9.3(8)\r\nhostname N9K-EDGE-01\r\n"))
				time.Sleep(80 * time.Millisecond)
				ch.Write([]byte("interface Ethernet1/1\r\n  description uplink\r\n  no shutdown\r\n"))
				// Split the returning prompt across two separate writes.
				ch.Write([]byte("N9K-EDGE"))
				time.Sleep(30 * time.Millisecond)
				ch.Write([]byte("-01# "))
				time.Sleep(200 * time.Millisecond)
				return
			}
		}
	})

	client := dialFakeSSH(t, net.JoinHostPort(ip, itoa(port)), 5*time.Second)
	svc := fastTestService()
	// CiscoDriver passes []string{"end"}, but NX-OS never emits "end".
	out, err := svc.runInteractiveCommand(client, []string{"terminal length 0"}, "show running-config", []string{"end"})
	if err != nil {
		t.Fatalf("expected NX-OS backup to succeed via prompt detection, got: %v", err)
	}
	if !strings.Contains(out, "description uplink") || !strings.Contains(out, "no shutdown") {
		t.Fatalf("NX-OS output truncated: %q", out)
	}
}

func TestInteractiveHuaweiWithHashSeparatorsAndBannerReturn(t *testing.T) {
	t.Parallel()
	ip, port, _ := startFakeSSHServer(t, nil, func(_ string, _ []byte, ch ssh.Channel) {
		ch.Write([]byte("\r\n<SW-CORE-01>"))
		scanner := bufio.NewScanner(ch)
		for scanner.Scan() {
			cmd := strings.TrimSpace(scanner.Text())
			switch cmd {
			case "screen-length 0 temporary":
				ch.Write([]byte("Info: The configuration takes effect on the current user terminal interface only.\r\n<SW-CORE-01>"))
			case "display current-configuration":
				ch.Write([]byte("display current-configuration\r\n#\r\nsysname SW-CORE-01\r\n#\r\n"))
				// Banner containing standalone "return" followed by pause longer than MarkerGrace.
				ch.Write([]byte("header login information %\r\nAuthorized only\r\nreturn\r\n"))
				time.Sleep(200 * time.Millisecond)
				ch.Write([]byte("%\r\n#\r\ninterface GigabitEthernet0/0/1\r\n description return path\r\n return\r\n#\r\n"))
				time.Sleep(200 * time.Millisecond)
				ch.Write([]byte("vlan batch 10 20\r\n#\r\nreturn\r\n<SW-CORE-01>"))
				time.Sleep(200 * time.Millisecond)
				return
			}
		}
	})

	client := dialFakeSSH(t, net.JoinHostPort(ip, itoa(port)), 5*time.Second)
	svc := fastTestService()
	out, err := svc.runInteractiveCommand(client, []string{"screen-length 0 temporary"}, "display current-configuration", []string{"return"})
	if err != nil {
		t.Fatalf("expected Huawei backup to succeed, got: %v", err)
	}
	for _, want := range []string{"sysname SW-CORE-01", "vlan batch 10 20", "return"} {
		if !strings.Contains(out, want) {
			t.Fatalf("Huawei output truncated (missing %q): %q", want, out)
		}
	}
	if strings.Contains(out, "screen-length 0 temporary") || strings.Contains(out, "<SW-CORE-01>") {
		t.Fatalf("interactive framing leaked into Huawei output: %q", out)
	}
}

func TestInteractiveEndMarkerCompletesWithoutPrompt(t *testing.T) {
	t.Parallel()
	ip, port, _ := startFakeSSHServer(t, nil, func(_ string, _ []byte, ch ssh.Channel) {
		// Device emits no initial prompt and finishes with Cisco "end\r\n" only.
		scanner := bufio.NewScanner(ch)
		for scanner.Scan() {
			if strings.TrimSpace(scanner.Text()) == "show running-config" {
				ch.Write([]byte("hostname IOS-EDGE\r\n!\r\nend\r\n"))
				time.Sleep(500 * time.Millisecond)
				return
			}
		}
	})

	client := dialFakeSSH(t, net.JoinHostPort(ip, itoa(port)), 5*time.Second)
	svc := fastTestService()
	svc.PromptTimeout = 80 * time.Millisecond
	out, err := svc.runInteractiveCommand(client, nil, "show running-config", []string{"end"})
	if err != nil {
		t.Fatalf("expected end marker completion, got: %v", err)
	}
	if !strings.Contains(out, "hostname IOS-EDGE") || !strings.Contains(out, "end\r\n") {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestExecCommandRejectsEmptyOutput(t *testing.T) {
	t.Parallel()
	ip, port, _ := startFakeSSHServer(t, nil, func(_ string, _ []byte, ch ssh.Channel) {
		ch.Write([]byte("   \r\n"))
		ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
	})

	client := dialFakeSSH(t, net.JoinHostPort(ip, itoa(port)), 5*time.Second)
	svc := fastTestService()
	out, err := svc.RunExecCommand(client, nil, "/export")
	if err == nil {
		t.Fatalf("expected empty exec output to fail, got: %q", out)
	}
	if !errors.Is(err, ErrEmptyConfig) {
		t.Fatalf("expected ErrEmptyConfig, got: %v", err)
	}
}

func TestHostKeyMismatchVsWrongPasswordRealHandshake(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	db := testutil.Database(t, &models.Node{})

	encPass, err := crypto.Encrypt("correct-pass")
	if err != nil {
		t.Fatal(err)
	}
	wrongEncPass, err := crypto.Encrypt("wrong-pass")
	if err != nil {
		t.Fatal(err)
	}

	makeServerConfig := func() *ssh.ServerConfig {
		return &ssh.ServerConfig{
			PasswordCallback: func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
				if string(password) == "correct-pass" {
					return &ssh.Permissions{}, nil
				}
				return nil, errors.New("invalid password")
			},
		}
	}

	ip1, port1, signer1 := startFakeSSHServer(t, makeServerConfig(), nil)
	node := models.Node{
		Name: "edge-r1", Vendor: "mikrotik", IP: ip1, Port: port1,
		Username: "backup", Password: encPass, Enabled: true,
	}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}

	svc := &SSHService{DB: db, ConnectBudget: 5 * time.Second}

	// 1. First connection persists host fingerprint (TOFU).
	client, err := svc.Connect(&node)
	if err != nil {
		t.Fatalf("TOFU connect failed: %v", err)
	}
	client.Close()

	wantFP := ssh.FingerprintSHA256(signer1.PublicKey())
	if node.SSHPublicFingerprint != wantFP {
		t.Fatalf("TOFU fingerprint mismatch: got %q, want %q", node.SSHPublicFingerprint, wantFP)
	}

	// 2. Wrong password with the SAME host key must still report invalid credentials.
	wrongPassNode := node
	wrongPassNode.Password = wrongEncPass
	if _, err := svc.Connect(&wrongPassNode); err == nil {
		t.Fatal("expected wrong password to fail")
	} else {
		if errors.Is(err, ErrHostKeyMismatch) {
			t.Fatalf("wrong password was misclassified as host key mismatch: %v", err)
		}
		if !strings.Contains(err.Error(), "Usuário ou senha incorretos") {
			t.Fatalf("unexpected wrong-password message: %q", err.Error())
		}
	}

	// 3. Different server host key with valid password must report host key mismatch,
	//    NOT "Usuário ou senha incorretos".
	ip2, port2, signer2 := startFakeSSHServer(t, makeServerConfig(), nil)
	replacedNode := node
	replacedNode.IP = ip2
	replacedNode.Port = port2
	if _, err := svc.Connect(&replacedNode); err == nil {
		t.Fatal("expected changed host key to fail")
	} else {
		if !errors.Is(err, ErrHostKeyMismatch) {
			t.Fatalf("expected ErrHostKeyMismatch, got: %v", err)
		}
		if !IsHostKeyMismatchError(err.Error()) {
			t.Fatalf("expected host key mismatch message, got: %q", err.Error())
		}
		if strings.Contains(err.Error(), "Usuário ou senha incorretos") {
			t.Fatalf("host key mismatch was misreported as wrong credentials: %q", err.Error())
		}
	}

	// 4. After explicitly clearing ssh_public_fingerprint, the next connection trusts the new key.
	if err := db.Model(&models.Node{}).Where("id = ?", node.ID).Updates(map[string]any{
		"ip": ip2, "port": port2, "ssh_public_fingerprint": "",
	}).Error; err != nil {
		t.Fatal(err)
	}
	var reloaded models.Node
	if err := db.First(&reloaded, node.ID).Error; err != nil {
		t.Fatal(err)
	}
	client2, err := svc.Connect(&reloaded)
	if err != nil {
		t.Fatalf("TOFU reconnect after reset failed: %v", err)
	}
	client2.Close()

	wantFP2 := ssh.FingerprintSHA256(signer2.PublicKey())
	if reloaded.SSHPublicFingerprint != wantFP2 {
		t.Fatalf("new TOFU fingerprint not persisted: got %q, want %q", reloaded.SSHPublicFingerprint, wantFP2)
	}
}

func TestPerformBackupRejectsDeviceErrorsAndAcceptsValidConfigsWithErrorWords(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	db := testutil.Database(t, &models.Node{})

	encPass, err := crypto.Encrypt("backup-pass")
	if err != nil {
		t.Fatal(err)
	}
	makeCfg := func() *ssh.ServerConfig {
		return &ssh.ServerConfig{
			PasswordCallback: func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
				if string(password) == "backup-pass" {
					return &ssh.Permissions{}, nil
				}
				return nil, errors.New("denied")
			},
		}
	}

	type vendorCase struct {
		name         string
		vendor       string
		errorOutput  string
		leakedNeedle string
		validOutput  string
		interactive  bool
		prompt       string
		prep         string
		mainCmd      string
	}

	cases := []vendorCase{
		{
			name:         "cisco",
			vendor:       "cisco",
			interactive:  true,
			prompt:       "SW>",
			prep:         "terminal length 0",
			mainCmd:      "show running-config",
			errorOutput:  "          ^\r\n% Invalid input detected at '^' marker.\r\n",
			leakedNeedle: "Invalid input",
			validOutput:  "Building configuration...\r\n!\r\nhostname SW\r\ninterface Gi0/1\r\n description % Invalid input detected at '^' marker.\r\n!\r\nend\r\n",
		},
		{
			name:         "huawei",
			vendor:       "huawei",
			interactive:  true,
			prompt:       "<LAB-huawei>",
			prep:         "screen-length 0 temporary",
			mainCmd:      "display current-configuration",
			errorOutput:  "          ^\r\nError: Unrecognized command found at '^' position.\r\n",
			leakedNeedle: "Unrecognized command",
			validOutput:  "!Software Version V200R019\r\n#\r\nsysname LAB-huawei\r\n#\r\ninterface Gi0/0/1\r\n description Error: Unrecognized command\r\n#\r\nreturn\r\n",
		},
		{
			name:         "hillstone",
			vendor:       "hillstone",
			interactive:  true,
			prompt:       "cgnat-lab# ",
			prep:         "terminal length 0",
			mainCmd:      "show configuration running",
			errorOutput:  "              ^-----unrecognized keyword running\r\n",
			leakedNeedle: "unrecognized keyword",
			validOutput:  "Building configuration.\r\nRunning configuration:\r\n!\r\nVersion 5.5R10\r\n\r\ninterface ethernet0/0\r\n  description \"unrecognized keyword\"\r\nexit\r\n\r\nEnd\r\n",
		},
		{
			name:         "mikrotik",
			vendor:       "mikrotik",
			interactive:  false,
			errorOutput:  "bad command name export (line 1 column 2)\n",
			leakedNeedle: "bad command name",
			validOutput:  "# 2026-12-24 by RouterOS 7.15\n/interface ethernet\nset ether1 comment=\"bad command name / not enough permissions\"\n",
		},
		{
			name:         "juniper",
			vendor:       "juniper",
			interactive:  false,
			errorOutput:  "error: unknown command: configuration\n",
			leakedNeedle: "unknown command",
			validOutput:  "## Last changed: 2026-12-24\ninterfaces {\n    ge-0/0/0 { description \"error: unknown command\"; }\n}\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/error_only_fails", func(t *testing.T) {
			ip, port, _ := startFakeSSHServer(t, makeCfg(), func(reqType string, _ []byte, ch ssh.Channel) {
				if !tc.interactive {
					ch.Write([]byte(tc.errorOutput))
					ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
					return
				}
				ch.Write([]byte(tc.prompt))
				scanner := bufio.NewScanner(ch)
				for scanner.Scan() {
					cmd := strings.TrimSpace(scanner.Text())
					switch cmd {
					case tc.prep, "terminal width 512":
						ch.Write([]byte(cmd + "\r\n" + tc.prompt))
					case tc.mainCmd:
						ch.Write([]byte(cmd + "\r\n" + tc.errorOutput + tc.prompt))
						time.Sleep(150 * time.Millisecond)
						return
					}
				}
			})

			node := models.Node{
				Name: "err-" + tc.name, Vendor: tc.vendor, IP: ip, Port: port,
				Username: "backup", Password: encPass, Enabled: true,
			}
			if err := db.Create(&node).Error; err != nil {
				t.Fatal(err)
			}
			svc := fastTestService()
			svc.DB = db
			out, err := svc.PerformBackup(&node)
			if err == nil {
				t.Fatalf("%s: expected device error output to fail, got success: %q", tc.name, out)
			}
			if !errors.Is(err, ErrDeviceCommandRejected) {
				t.Fatalf("%s: expected ErrDeviceCommandRejected, got: %v", tc.name, err)
			}
			if strings.Contains(err.Error(), tc.leakedNeedle) {
				t.Fatalf("%s: error message leaked raw device output: %q", tc.name, err.Error())
			}
			if !strings.Contains(err.Error(), "permissão") {
				t.Fatalf("%s: expected actionable pt-BR error message, got: %q", tc.name, err.Error())
			}
		})

		t.Run(tc.name+"/valid_config_with_error_words_succeeds", func(t *testing.T) {
			ip, port, _ := startFakeSSHServer(t, makeCfg(), func(reqType string, _ []byte, ch ssh.Channel) {
				if !tc.interactive {
					ch.Write([]byte(tc.validOutput))
					ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
					return
				}
				ch.Write([]byte(tc.prompt))
				scanner := bufio.NewScanner(ch)
				for scanner.Scan() {
					cmd := strings.TrimSpace(scanner.Text())
					switch cmd {
					case tc.prep, "terminal width 512":
						ch.Write([]byte(cmd + "\r\n" + tc.prompt))
					case tc.mainCmd:
						ch.Write([]byte(cmd + "\r\n" + tc.validOutput + tc.prompt))
						time.Sleep(150 * time.Millisecond)
						return
					}
				}
			})

			node := models.Node{
				Name: "ok-" + tc.name, Vendor: tc.vendor, IP: ip, Port: port,
				Username: "backup", Password: encPass, Enabled: true,
			}
			if err := db.Create(&node).Error; err != nil {
				t.Fatal(err)
			}
			svc := fastTestService()
			svc.DB = db
			out, err := svc.PerformBackup(&node)
			if err != nil {
				t.Fatalf("%s: valid config with error words failed: %v", tc.name, err)
			}
			if !strings.Contains(out, tc.leakedNeedle) {
				t.Fatalf("%s: valid config content lost: %q", tc.name, out)
			}
		})
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}

func TestValidText(t *testing.T) {
	got := validText("caf\xc3\xa9\nS\xe3o\x00 Paulo\n")
	if got != "café\nSão Paulo\n" {
		t.Fatalf("got %q", got)
	}
}

func TestNegotiationFailureIsNotAWrongPassword(t *testing.T) {
	for raw, want := range map[string]string{
		"ssh: handshake failed: ssh: no common algorithm for key exchange":                 "algoritmos",
		"ssh: handshake failed: read tcp: connection reset by peer":                        "antes do login",
		"ssh: handshake failed: ssh: unable to authenticate, attempted methods [password]": "senha incorretos",
		"ssh: handshake failed: read tcp: i/o timeout":                                     "não respondeu",
	} {
		if got := translateSSHError(errors.New(raw)).Error(); !strings.Contains(got, want) {
			t.Errorf("%s -> %s", raw, got)
		}
	}
}
