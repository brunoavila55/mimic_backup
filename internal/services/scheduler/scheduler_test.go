package scheduler

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mimic/internal/models"
	"mimic/internal/services/ssh"
	"mimic/internal/testutil"
	"mimic/pkg/crypto"

	gossh "golang.org/x/crypto/ssh"
)

func TestNodeLockRejectsConcurrentBackup(t *testing.T) {
	s := &SchedulerService{}
	const nodeID = uint(42)
	if !s.tryLockNode(nodeID) {
		t.Fatal("first lock should succeed")
	}
	if s.tryLockNode(nodeID) {
		t.Fatal("concurrent lock for the same node should fail")
	}
	s.unlockNode(nodeID)
	if !s.tryLockNode(nodeID) {
		t.Fatal("lock should become available after unlock")
	}
	s.unlockNode(nodeID)
}

func TestNodeLocksAreIndependent(t *testing.T) {
	s := &SchedulerService{}
	if !s.tryLockNode(1) || !s.tryLockNode(2) {
		t.Fatal("different nodes should be able to run concurrently")
	}
	s.unlockNode(1)
	s.unlockNode(2)
}

func TestNextRunAfterNoPreferredTimeFallsBackToRollingInterval(t *testing.T) {
	after := time.Date(2026, 3, 10, 9, 15, 0, 0, time.UTC)
	got := NextRunAfter(after, 6, "", "")
	want := after.Add(6 * time.Hour)
	if !got.Equal(want) {
		t.Fatalf("expected rolling interval %v, got %v", want, got)
	}
}

func TestNextRunAfterDailyAnchorsToTimeOfDay(t *testing.T) {
	// Before the anchor time today: should run later today.
	before := time.Date(2026, 3, 10, 1, 0, 0, 0, time.UTC)
	got := NextRunAfter(before, 24, "02:00", "")
	want := time.Date(2026, 3, 10, 2, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}

	// After the anchor time today: should roll over to tomorrow.
	after := time.Date(2026, 3, 10, 3, 0, 0, 0, time.UTC)
	got = NextRunAfter(after, 24, "02:00", "")
	want = time.Date(2026, 3, 11, 2, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

func TestNextRunAfterSubDailyAlignsToSlots(t *testing.T) {
	// hour=02:00, freq=6h -> slots at 02:00, 08:00, 14:00, 20:00.
	after := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	got := NextRunAfter(after, 6, "02:00", "")
	want := time.Date(2026, 3, 10, 14, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

func TestNextRunAfterWeeklyAnchorsToWeekday(t *testing.T) {
	// backup_day "2" = Wednesday (0=Monday..6=Sunday). 2026-03-10 is a Tuesday.
	after := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	got := NextRunAfter(after, 168, "03:00", "2")
	want := time.Date(2026, 3, 11, 3, 0, 0, 0, time.UTC) // next Wednesday
	if !got.Equal(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
	if got.Weekday() != time.Wednesday {
		t.Fatalf("expected Wednesday, got %v", got.Weekday())
	}
}

func TestRunBackupUsesLatestScheduleAfterConcurrentEdit(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	db := testutil.Database(t, &models.Node{}, &models.NodeBackup{}, &models.BackupRoutine{}, &models.AlertRule{}, &models.SystemLog{})

	encPass, err := crypto.Encrypt("pass123")
	if err != nil {
		t.Fatal(err)
	}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	serverCfg := &gossh.ServerConfig{
		PasswordCallback: func(_ gossh.ConnMetadata, password []byte) (*gossh.Permissions, error) {
			if string(password) == "pass123" {
				return &gossh.Permissions{}, nil
			}
			return nil, errors.New("bad password")
		},
	}
	serverCfg.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	sshStarted := make(chan struct{})
	releaseSSH := make(chan struct{})
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			return
		}
		defer raw.Close()
		conn, channels, requests, err := gossh.NewServerConn(raw, serverCfg)
		if err != nil {
			return
		}
		defer conn.Close()
		go gossh.DiscardRequests(requests)
		for incoming := range channels {
			ch, reqs, err := incoming.Accept()
			if err != nil {
				return
			}
			defer ch.Close()
			for req := range reqs {
				if req.WantReply {
					req.Reply(true, nil)
				}
				if req.Type == "exec" {
					close(sshStarted)
					<-releaseSSH
					ch.Write([]byte("/system identity set name=edge-r1\n"))
					ch.SendRequest("exit-status", false, gossh.Marshal(struct{ Status uint32 }{0}))
					return
				}
			}
		}
	}()

	tcpAddr := listener.Addr().(*net.TCPAddr)
	node := models.Node{
		Name: "edge-r1", Vendor: "mikrotik", IP: tcpAddr.IP.String(), Port: tcpAddr.Port,
		Username: "backup", Password: encPass, Enabled: true,
		ScheduleType: "individual", Frequency: "24",
	}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}

	sch := &SchedulerService{db: db, ssh: &ssh.SSHService{DB: db, ConnectBudget: 5 * time.Second}}
	// Start backup using the pre-edit 24h snapshot of the node.
	done := make(chan struct{})
	go func() {
		defer close(done)
		sch.runBackup(&node)
	}()

	<-sshStarted
	// Operator changes schedule to 1h while backup is in flight.
	if err := db.Model(&models.Node{}).Where("id = ?", node.ID).Update("frequency", "1").Error; err != nil {
		t.Fatal(err)
	}
	close(releaseSSH)
	<-done

	var updated models.Node
	if err := db.First(&updated, node.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.LastStatus != "success" || updated.NextBackupAt == nil || updated.LastBackupAt == nil {
		t.Fatalf("unexpected backup result: status=%q last=%v next=%v err=%q", updated.LastStatus, updated.LastBackupAt, updated.NextBackupAt, updated.LastError)
	}
	delta := updated.NextBackupAt.Sub(*updated.LastBackupAt)
	if delta > 2*time.Hour {
		t.Fatalf("backup completion overwrote next_backup_at with stale 24h schedule (delta=%v)", delta)
	}
}

func startSchedulerSSHServer(t *testing.T, handler func(reqType string, ch gossh.Channel)) (string, int) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	serverCfg := &gossh.ServerConfig{
		PasswordCallback: func(_ gossh.ConnMetadata, password []byte) (*gossh.Permissions, error) {
			if string(password) == "pass123" {
				return &gossh.Permissions{}, nil
			}
			return nil, errors.New("bad password")
		},
	}
	serverCfg.AddHostKey(signer)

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
				conn, channels, requests, err := gossh.NewServerConn(c, serverCfg)
				if err != nil {
					return
				}
				defer conn.Close()
				go gossh.DiscardRequests(requests)
				for incoming := range channels {
					ch, reqs, err := incoming.Accept()
					if err != nil {
						return
					}
					go func(channel gossh.Channel, chReqs <-chan *gossh.Request) {
						defer channel.Close()
						for req := range chReqs {
							if req.WantReply {
								req.Reply(true, nil)
							}
							if req.Type == "shell" || req.Type == "exec" {
								handler(req.Type, channel)
								return
							}
						}
					}(ch, reqs)
				}
			}(raw)
		}
	}()

	addr := listener.Addr().(*net.TCPAddr)
	return addr.IP.String(), addr.Port
}

func TestHuaweiChangingLoginTimeProducesSingleVersion(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	db := testutil.Database(t, &models.Node{}, &models.NodeBackup{}, &models.BackupRoutine{}, &models.AlertRule{}, &models.SystemLog{})

	encPass, err := crypto.Encrypt("pass123")
	if err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	ip, port := startSchedulerSSHServer(t, func(_ string, ch gossh.Channel) {
		n := calls.Add(1)
		loginTime := fmt.Sprintf("2026-12-24 13:35:%02d", 20+n)
		ch.Write([]byte("Info: The max number of VTY users is 5, and the number\r\n      of current VTY users on line is 1.\r\n      The current login time is " + loginTime + ".\r\n<LAB-huawei>"))
		scanner := bufio.NewScanner(ch)
		for scanner.Scan() {
			cmd := strings.TrimSpace(scanner.Text())
			switch cmd {
			case "screen-length 0 temporary":
				ch.Write([]byte("<LAB-huawei>screen-length 0 temporary\r\nInfo: The configuration takes effect on the current user terminal interface only.\r\n<LAB-huawei>"))
			case "display current-configuration":
				ch.Write([]byte("<LAB-huawei>display current-configuration\r\n!Software Version V200R019\r\n#\r\nsysname LAB-huawei\r\n#\r\nvlan batch 10 20\r\n#\r\nreturn\r\n<LAB-huawei>"))
				time.Sleep(100 * time.Millisecond)
				return
			}
		}
	})

	node := models.Node{
		Name: "lab-huawei", Vendor: "huawei", IP: ip, Port: port,
		Username: "backup", Password: encPass, Enabled: true,
		ScheduleType: "individual", Frequency: "24",
	}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}

	sch := &SchedulerService{
		db: db,
		ssh: &ssh.SSHService{
			DB:             db,
			ConnectBudget:  5 * time.Second,
			CommandTimeout: 4 * time.Second,
			PromptTimeout:  300 * time.Millisecond,
			PromptSettle:   25 * time.Millisecond,
			MarkerGrace:    100 * time.Millisecond,
		},
	}

	sch.runBackup(&node)
	sch.runBackup(&node)

	var backups []models.NodeBackup
	if err := db.Where("node_id = ? AND status = 'success'", node.ID).Order("version asc").Find(&backups).Error; err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("expected 1 backup version across two logins with different timestamps, got %d", len(backups))
	}
	for _, forbidden := range []string{"current login time", "screen-length 0 temporary", "<LAB-huawei>"} {
		if strings.Contains(backups[0].Config, forbidden) {
			t.Fatalf("saved Huawei backup still contains login/prompt noise %q: %q", forbidden, backups[0].Config)
		}
	}
}

func TestUpgradeOldFormatBackupNoFalseVersionAndAccurateSingleLineDiff(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")

	cases := []struct {
		name      string
		vendor    string
		prompt    string
		prep      string
		mainCmd   string
		oldSaved  string
		sameBody  string
		diffBody  string
		loginText string
	}{
		{
			name:      "huawei",
			vendor:    "huawei",
			prompt:    "<LAB-huawei>",
			prep:      "screen-length 0 temporary",
			mainCmd:   "display current-configuration",
			loginText: "Info: The max number of VTY users is 5, and the number\r\n      of current VTY users on line is 1.\r\n      The current login time is 2026-12-24 14:00:00.\r\n",
			oldSaved: strings.Join([]string{
				"Info: The max number of VTY users is 5, and the number",
				"      of current VTY users on line is 1.",
				"      The current login time is 2026-12-24 13:35:21.",
				"<LAB-huawei>screen-length 0 temporary",
				"<LAB-huawei>display current-configuration",
				"!Software Version V200R019",
				"#",
				"sysname LAB-huawei",
				"#",
				"interface GigabitEthernet0/0/1",
				" description uplink-v1",
				"#",
				"return",
				"<LAB-huawei>",
			}, "\r\n"),
			sameBody: "!Software Version V200R019\r\n#\r\nsysname LAB-huawei\r\n#\r\ninterface GigabitEthernet0/0/1\r\n description uplink-v1\r\n#\r\nreturn\r\n",
			diffBody: "!Software Version V200R019\r\n#\r\nsysname LAB-huawei\r\n#\r\ninterface GigabitEthernet0/0/1\r\n description uplink-v2\r\n#\r\nreturn\r\n",
		},
		{
			name:      "cisco",
			vendor:    "cisco",
			prompt:    "SW-CORE#",
			prep:      "terminal length 0",
			mainCmd:   "show running-config",
			loginText: "User Access Verification\r\nLast login: Thu Dec 24 14:00:00 2026 from 198.51.100.5\r\n",
			oldSaved: strings.Join([]string{
				"User Access Verification",
				"Last login: Thu Dec 24 13:35:21 2026 from 198.51.100.5",
				"SW-CORE#terminal length 0",
				"SW-CORE#show running-config",
				"Building configuration...",
				"!",
				"version 15.2",
				"hostname SW-CORE",
				"interface GigabitEthernet0/1",
				" description uplink-v1",
				"!",
				"end",
				"SW-CORE#",
			}, "\r\n"),
			sameBody: "Building configuration...\r\n!\r\nversion 15.2\r\nhostname SW-CORE\r\ninterface GigabitEthernet0/1\r\n description uplink-v1\r\n!\r\nend\r\n",
			diffBody: "Building configuration...\r\n!\r\nversion 15.2\r\nhostname SW-CORE\r\ninterface GigabitEthernet0/1\r\n description uplink-v2\r\n!\r\nend\r\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.Database(t, &models.Node{}, &models.NodeBackup{}, &models.BackupRoutine{}, &models.AlertRule{}, &models.SystemLog{})
			encPass, err := crypto.Encrypt("pass123")
			if err != nil {
				t.Fatal(err)
			}

			var serveChanged atomic.Bool
			ip, port := startSchedulerSSHServer(t, func(_ string, ch gossh.Channel) {
				ch.Write([]byte(tc.loginText + tc.prompt))
				scanner := bufio.NewScanner(ch)
				for scanner.Scan() {
					cmd := strings.TrimSpace(scanner.Text())
					switch cmd {
					case tc.prep:
						ch.Write([]byte(tc.prompt + cmd + "\r\n" + tc.prompt))
					case tc.mainCmd:
						body := tc.sameBody
						if serveChanged.Load() {
							body = tc.diffBody
						}
						ch.Write([]byte(tc.prompt + cmd + "\r\n" + body + tc.prompt))
						time.Sleep(100 * time.Millisecond)
						return
					}
				}
			})

			node := models.Node{
				Name: "upgrade-" + tc.name, Vendor: tc.vendor, IP: ip, Port: port,
				Username: "backup", Password: encPass, Enabled: true,
				ScheduleType: "individual", Frequency: "24", LastStatus: "success",
			}
			if err := db.Create(&node).Error; err != nil {
				t.Fatal(err)
			}

			// Seed v1 in the legacy pre-upgrade format (contains login banner, prompts, echo).
			oldHash := fmt.Sprintf("%x", sha256.Sum256([]byte(tc.oldSaved)))
			v1 := models.NodeBackup{
				NodeID: node.ID, Version: 1, Status: "success",
				Config: tc.oldSaved, Hash: oldHash,
			}
			if err := db.Create(&v1).Error; err != nil {
				t.Fatal(err)
			}
			// Seed an enabled drift alert rule (blocked loopback target fails fast without
			// network I/O and writes a system_logs entry when Dispatch is invoked).
			encHook, err := crypto.Encrypt("http://127.0.0.1:1/hook")
			if err != nil {
				t.Fatal(err)
			}
			rule := models.AlertRule{
				Name: "Drift", TargetGroup: "*", Enabled: true,
				Provider: "webhook", WebhookURL: encHook, AlertOnDiff: true,
			}
			if err := db.Create(&rule).Error; err != nil {
				t.Fatal(err)
			}

			sch := &SchedulerService{
				db: db,
				ssh: &ssh.SSHService{
					DB:             db,
					ConnectBudget:  5 * time.Second,
					CommandTimeout: 4 * time.Second,
					PromptTimeout:  300 * time.Millisecond,
					PromptSettle:   25 * time.Millisecond,
					MarkerGrace:    100 * time.Millisecond,
				},
			}

			// 1. Same config after upgrade: MUST NOT create v2, MUST NOT dispatch alert, MUST NOT rewrite v1.
			sch.runBackup(&node)
			time.Sleep(50 * time.Millisecond)
			var backups []models.NodeBackup
			db.Where("node_id = ? AND status = 'success'", node.ID).Order("version asc").Find(&backups)
			if len(backups) != 1 {
				t.Fatalf("%s: expected no new version for unchanged config after upgrade, got %d versions", tc.name, len(backups))
			}
			if backups[0].Config != tc.oldSaved {
				t.Fatalf("%s: legacy v1 backup was rewritten", tc.name)
			}
			var alertLogs int64
			db.Model(&models.SystemLog{}).Where("category = 'system'").Count(&alertLogs)
			if alertLogs != 0 {
				t.Fatalf("%s: drift alert fired for unchanged config after upgrade (%d logs)", tc.name, alertLogs)
			}

			// 2. Real 1-line config change: MUST create exactly v2 with +1/-1 diff (no login lines counted) and dispatch alert.
			serveChanged.Store(true)
			sch.runBackup(&node)
			db.Where("node_id = ? AND status = 'success'", node.ID).Order("version asc").Find(&backups)
			if len(backups) != 2 {
				t.Fatalf("%s: expected 2 versions after 1-line change, got %d", tc.name, len(backups))
			}
			v2 := backups[1]
			if v2.Version != 2 || v2.DiffAdditions != 1 || v2.DiffDeletions != 1 {
				t.Fatalf("%s: expected v2 with +1/-1 diff, got v%d (+%d/-%d)", tc.name, v2.Version, v2.DiffAdditions, v2.DiffDeletions)
			}
			if backups[0].Config != tc.oldSaved {
				t.Fatalf("%s: legacy v1 backup was modified during v2 save", tc.name)
			}
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				db.Model(&models.SystemLog{}).Where("category = 'system'").Count(&alertLogs)
				if alertLogs >= 1 {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if alertLogs < 1 {
				t.Fatalf("%s: expected drift alert to be dispatched for real 1-line config change", tc.name)
			}
		})
	}
}

func TestSchedulerRejectsCiscoUnprivilegedErrorWithoutSavingVersion(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	db := testutil.Database(t, &models.Node{}, &models.NodeBackup{}, &models.BackupRoutine{}, &models.AlertRule{}, &models.SystemLog{})

	encPass, err := crypto.Encrypt("pass123")
	if err != nil {
		t.Fatal(err)
	}

	ip, port := startSchedulerSSHServer(t, func(_ string, ch gossh.Channel) {
		ch.Write([]byte("SW>"))
		scanner := bufio.NewScanner(ch)
		for scanner.Scan() {
			cmd := strings.TrimSpace(scanner.Text())
			switch cmd {
			case "terminal length 0":
				ch.Write([]byte("terminal length 0\r\nSW>"))
			case "show running-config":
				ch.Write([]byte("show running-config\r\n          ^\r\n% Invalid input detected at '^' marker.\r\nSW>"))
				time.Sleep(100 * time.Millisecond)
				return
			}
		}
	})

	node := models.Node{
		Name: "sw-unpriv", Vendor: "cisco", IP: ip, Port: port,
		Username: "viewer", Password: encPass, Enabled: true,
		ScheduleType: "individual", Frequency: "24",
	}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}

	sch := &SchedulerService{
		db: db,
		ssh: &ssh.SSHService{
			DB:             db,
			ConnectBudget:  5 * time.Second,
			CommandTimeout: 4 * time.Second,
			PromptTimeout:  300 * time.Millisecond,
			PromptSettle:   25 * time.Millisecond,
			MarkerGrace:    100 * time.Millisecond,
		},
	}

	sch.runBackup(&node)

	var updated models.Node
	db.First(&updated, node.ID)
	if updated.LastStatus != "error" {
		t.Fatalf("expected status=error, got %q", updated.LastStatus)
	}
	if strings.Contains(updated.LastError, "Invalid input") || !strings.Contains(updated.LastError, "permissão") {
		t.Fatalf("unexpected last_error: %q", updated.LastError)
	}

	var successCount int64
	db.Model(&models.NodeBackup{}).Where("node_id = ? AND status = 'success'", node.ID).Count(&successCount)
	if successCount != 0 {
		t.Fatalf("expected 0 successful backups saved, got %d", successCount)
	}

	var logs []models.SystemLog
	db.Where("category = 'backup'").Find(&logs)
	for _, entry := range logs {
		if strings.Contains(entry.Message, "Invalid input") || strings.Contains(entry.Details, "Invalid input") {
			t.Fatalf("raw device error output leaked into system_logs: %+v", entry)
		}
	}
}

func TestAccentsAreStoredAndSaveFailureWaitsForTheNextRun(t *testing.T) {
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	db := testutil.Database(t, &models.Credential{}, &models.AccessAgent{}, &models.BackupRoutine{}, &models.Node{}, &models.NodeBackup{}, &models.AlertRule{}, &models.SystemLog{})
	encPass, err := crypto.Encrypt("pass123")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	ip, port := startSchedulerSSHServer(t, func(_ string, ch gossh.Channel) {
		n := calls.Add(1)
		fmt.Fprintf(ch, "/interface ethernet\nset ether%d comment=\"S\xe3o Paulo\"\n", n)
		ch.SendRequest("exit-status", false, gossh.Marshal(struct{ Status uint32 }{0}))
	})
	node := models.Node{Name: "n", Vendor: "mikrotik", IP: ip, Port: port, Username: "u", Password: encPass, Enabled: true}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	s := NewScheduler(db)
	s.CheckBackups()
	var saved models.NodeBackup
	if err := db.Where("status = 'success'").First(&saved).Error; err != nil || !strings.Contains(saved.Config, "São Paulo") {
		t.Fatalf("backup not stored: %v %q", err, saved.Config)
	}

	// The database now refuses new versions.
	if err := db.Exec("ALTER TABLE node_backups ADD CONSTRAINT refuse CHECK (status <> 'success') NOT VALID").Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&models.Node{}).Where("id = ?", node.ID).Update("next_backup_at", time.Now().Add(-time.Hour))
	s.CheckBackups()
	s.CheckBackups()
	db.First(&node, node.ID)
	if calls.Load() != 2 || node.LastStatus != "error" || node.LastError == "" || !node.NextBackupAt.After(time.Now()) {
		t.Fatalf("calls=%d status=%q error=%q next=%v", calls.Load(), node.LastStatus, node.LastError, node.NextBackupAt)
	}
}
