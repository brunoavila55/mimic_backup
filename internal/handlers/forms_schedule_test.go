package handlers

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"mimic/internal/models"
	"mimic/internal/services/scheduler"
	"mimic/internal/testutil"

	"github.com/gofiber/fiber/v2"
)

func TestNormalizeNodeGroupUnicode(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"água branca", "Água Branca"},
		{"são paulo", "São Paulo"},
		{"SÃO PAULO", "São Paulo"},
		{"  çedilha   óculos  ", "Çedilha Óculos"},
		{"core network", "Core Network"},
		{"", "General"},
		{"é", "É"},
	}
	for _, tc := range cases {
		got := normalizeNodeGroup(tc.in)
		if !utf8.ValidString(got) {
			t.Fatalf("normalizeNodeGroup(%q) returned invalid UTF-8: %x", tc.in, []byte(got))
		}
		if got != tc.want {
			t.Fatalf("normalizeNodeGroup(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSaveNodeAccentedGroupAndHostKeyPreservedOnIPChange(t *testing.T) {
	db := testutil.Database(t, &models.Node{}, &models.BackupRoutine{}, &models.Credential{}, &models.AccessAgent{}, &models.SystemLog{})
	app := fiber.New(fiber.Config{Views: testViews{}})
	h := &FormHandler{DB: db}
	app.Post("/nodes/save", h.SaveNode)
	app.Post("/nodes/save/:id", h.SaveNode)

	// Create node with accented group and tags.
	values := url.Values{
		"name":          {"sw-agua-branca"},
		"ip":            {"192.0.2.10"},
		"vendor":        {"cisco"},
		"port":          {"22"},
		"group":         {"água branca"},
		"tags":          {"são paulo, crítico"},
		"schedule_type": {"individual"},
		"frequency":     {"24"},
		"enabled":       {"on"},
	}
	req := httptest.NewRequest("POST", "/nodes/save", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != fiber.StatusFound {
		t.Fatalf("saving accented group failed with HTTP %d", resp.StatusCode)
	}

	var node models.Node
	if err := db.Where("name = ?", "sw-agua-branca").First(&node).Error; err != nil {
		t.Fatal(err)
	}
	if node.Group != "Água Branca" {
		t.Fatalf("got group %q, want %q", node.Group, "Água Branca")
	}
	if node.Tags != "são-paulo, crítico" {
		t.Fatalf("got tags %q, want %q", node.Tags, "são-paulo, crítico")
	}

	// Pin an SSH host fingerprint, then change the node's IP: fingerprint must NOT be cleared automatically.
	if err := db.Model(&models.Node{}).Where("id = ?", node.ID).Update("ssh_public_fingerprint", "SHA256:pinned-key").Error; err != nil {
		t.Fatal(err)
	}
	values.Set("ip", "192.0.2.99")
	req = httptest.NewRequest("POST", fmt.Sprintf("/nodes/save/%d", node.ID), strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err = app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != fiber.StatusFound {
		t.Fatalf("updating IP failed with HTTP %d", resp.StatusCode)
	}

	var after models.Node
	db.First(&after, node.ID)
	if after.IP != "192.0.2.99" {
		t.Fatalf("expected updated IP, got %q", after.IP)
	}
	if after.SSHPublicFingerprint != "SHA256:pinned-key" {
		t.Fatalf("SSH host fingerprint was cleared automatically on IP edit: %q", after.SSHPublicFingerprint)
	}
}

func TestSaveNodeReschedulingNoOpAndNeverBackedUp(t *testing.T) {
	db := testutil.Database(t, &models.Node{}, &models.BackupRoutine{}, &models.Credential{}, &models.AccessAgent{}, &models.SystemLog{})
	fixedNow := time.Date(2026, 5, 10, 10, 0, 0, 0, time.UTC)

	app := fiber.New(fiber.Config{Views: testViews{}})
	h := &FormHandler{DB: db, Now: func() time.Time { return fixedNow }}
	app.Post("/nodes/save/:id", h.SaveNode)

	tomorrow := time.Date(2026, 5, 11, 2, 0, 0, 0, time.UTC)
	routine := models.BackupRoutine{Name: "Cada 6h", Frequency: "6", BackupHour: "02:00", Enabled: true}
	if err := db.Create(&routine).Error; err != nil {
		t.Fatal(err)
	}

	backedUp := models.Node{
		Name: "edge-01", IP: "198.51.100.1", Vendor: "cisco", Port: 22,
		ScheduleType: "individual", Frequency: "24", BackupHour: "02:00",
		Enabled: true, NextBackupAt: &tomorrow,
	}
	neverBackedUp := models.Node{
		Name: "edge-new", IP: "198.51.100.2", Vendor: "cisco", Port: 22,
		ScheduleType: "individual", Frequency: "24", BackupHour: "02:00",
		Enabled: true, NextBackupAt: nil,
	}
	if err := db.Create(&backedUp).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&neverBackedUp).Error; err != nil {
		t.Fatal(err)
	}

	submit := func(id uint, values url.Values) {
		t.Helper()
		req := httptest.NewRequest("POST", fmt.Sprintf("/nodes/save/%d", id), strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != fiber.StatusFound {
			t.Fatalf("SaveNode(%d) returned HTTP %d", id, resp.StatusCode)
		}
	}

	// 1. No-op schedule edit (rename only) must NOT postpone next_backup_at.
	submit(backedUp.ID, url.Values{
		"name": {"edge-01-renamed"}, "ip": {"198.51.100.1"}, "vendor": {"cisco"}, "port": {"22"},
		"schedule_type": {"individual"}, "frequency": {"24"}, "backup_hour": {"02:00"}, "enabled": {"on"},
	})
	var got models.Node
	db.First(&got, backedUp.ID)
	if got.NextBackupAt == nil || !got.NextBackupAt.Equal(tomorrow) {
		t.Fatalf("no-op edit modified next_backup_at: got %v, want %v", got.NextBackupAt, tomorrow)
	}

	// 2. Changing frequency 24h -> 1h must reschedule immediately using NextRunAfter rules.
	submit(backedUp.ID, url.Values{
		"name": {"edge-01-renamed"}, "ip": {"198.51.100.1"}, "vendor": {"cisco"}, "port": {"22"},
		"schedule_type": {"individual"}, "frequency": {"1"}, "backup_hour": {"02:00"}, "enabled": {"on"},
	})
	db.First(&got, backedUp.ID)
	want1h := scheduler.NextRunAfter(fixedNow, 1, "02:00", "")
	if got.NextBackupAt == nil || !got.NextBackupAt.Equal(want1h) {
		t.Fatalf("24h->1h reschedule failed: got %v, want %v", got.NextBackupAt, want1h)
	}

	// 3. Switching to routine must recompute using the routine's schedule.
	submit(backedUp.ID, url.Values{
		"name": {"edge-01-renamed"}, "ip": {"198.51.100.1"}, "vendor": {"cisco"}, "port": {"22"},
		"schedule_type": {"routine"}, "routine_id": {fmt.Sprint(routine.ID)}, "frequency": {"1"}, "backup_hour": {"02:00"}, "enabled": {"on"},
	})
	db.First(&got, backedUp.ID)
	wantRoutine := scheduler.NextRunAfter(fixedNow, 6, "02:00", "")
	if got.NextBackupAt == nil || !got.NextBackupAt.Equal(wantRoutine) {
		t.Fatalf("switch to routine reschedule failed: got %v, want %v", got.NextBackupAt, wantRoutine)
	}

	// 4. Node never backed up (NULL next_backup_at) must keep NULL so it still runs at once.
	submit(neverBackedUp.ID, url.Values{
		"name": {"edge-new"}, "ip": {"198.51.100.2"}, "vendor": {"cisco"}, "port": {"22"},
		"schedule_type": {"individual"}, "frequency": {"1"}, "backup_hour": {"02:00"}, "enabled": {"on"},
	})
	var gotNew models.Node
	db.First(&gotNew, neverBackedUp.ID)
	if gotNew.NextBackupAt != nil {
		t.Fatalf("node never backed up should keep NULL next_backup_at, got %v", gotNew.NextBackupAt)
	}
}

func TestSaveRoutineReschedulesLinkedNodesAndRespectsNoOp(t *testing.T) {
	db := testutil.Database(t, &models.Node{}, &models.BackupRoutine{}, &models.SystemLog{})
	fixedNow := time.Date(2026, 5, 10, 10, 0, 0, 0, time.UTC)

	app := fiber.New(fiber.Config{Views: testViews{}})
	h := &FormHandler{DB: db, Now: func() time.Time { return fixedNow }}
	app.Post("/settings/routines/save/:id", h.SaveRoutine)

	routine := models.BackupRoutine{Name: "Diária", Frequency: "24", BackupHour: "02:00", Enabled: true}
	if err := db.Create(&routine).Error; err != nil {
		t.Fatal(err)
	}

	tomorrow := time.Date(2026, 5, 11, 2, 0, 0, 0, time.UTC)
	followed := models.Node{
		Name: "n-followed", IP: "203.0.113.1", Vendor: "cisco", Port: 22,
		ScheduleType: "routine", RoutineID: &routine.ID, Enabled: true, NextBackupAt: &tomorrow,
	}
	neverRun := models.Node{
		Name: "n-never", IP: "203.0.113.2", Vendor: "cisco", Port: 22,
		ScheduleType: "routine", RoutineID: &routine.ID, Enabled: true, NextBackupAt: nil,
	}
	individual := models.Node{
		Name: "n-individual", IP: "203.0.113.3", Vendor: "cisco", Port: 22,
		ScheduleType: "individual", RoutineID: &routine.ID, Frequency: "24", Enabled: true, NextBackupAt: &tomorrow,
	}
	for _, n := range []*models.Node{&followed, &neverRun, &individual} {
		if err := db.Create(n).Error; err != nil {
			t.Fatal(err)
		}
	}

	submit := func(values url.Values) {
		t.Helper()
		req := httptest.NewRequest("POST", fmt.Sprintf("/settings/routines/save/%d", routine.ID), strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != fiber.StatusFound {
			t.Fatalf("SaveRoutine returned HTTP %d", resp.StatusCode)
		}
	}

	// 1. No-op schedule edit (rename only) must not alter linked nodes.
	submit(url.Values{
		"name": {"Diária Renomeada"}, "description": {"obs"},
		"frequency": {"24"}, "backup_hour": {"02:00"}, "enabled": {"on"},
	})
	var gotFollowed models.Node
	db.First(&gotFollowed, followed.ID)
	if gotFollowed.NextBackupAt == nil || !gotFollowed.NextBackupAt.Equal(tomorrow) {
		t.Fatalf("no-op routine edit changed next_backup_at: got %v, want %v", gotFollowed.NextBackupAt, tomorrow)
	}

	// 2. Changing frequency 24h -> 1h updates followed nodes with next_backup_at, keeps NULL as NULL,
	//    and leaves individual nodes untouched.
	submit(url.Values{
		"name": {"Diária Renomeada"}, "description": {"obs"},
		"frequency": {"1"}, "backup_hour": {"02:00"}, "enabled": {"on"},
	})
	want1h := scheduler.NextRunAfter(fixedNow, 1, "02:00", "")

	db.First(&gotFollowed, followed.ID)
	if gotFollowed.NextBackupAt == nil || !gotFollowed.NextBackupAt.Equal(want1h) {
		t.Fatalf("followed node not rescheduled: got %v, want %v", gotFollowed.NextBackupAt, want1h)
	}
	var gotNever models.Node
	db.First(&gotNever, neverRun.ID)
	if gotNever.NextBackupAt != nil {
		t.Fatalf("never-backed-up routine node should keep NULL next_backup_at, got %v", gotNever.NextBackupAt)
	}
	var gotIndividual models.Node
	db.First(&gotIndividual, individual.ID)
	if gotIndividual.NextBackupAt == nil || !gotIndividual.NextBackupAt.Equal(tomorrow) {
		t.Fatalf("individual node should not be altered by routine edit: got %v, want %v", gotIndividual.NextBackupAt, tomorrow)
	}
}
