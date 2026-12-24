package httpapi

import (
	"testing"
	"time"

	"mimic/internal/network/store"
)

func TestCollectionStatus(t *testing.T) {
	now := time.Now()
	at := func(h int) *time.Time { v := now.Add(time.Duration(h) * time.Hour); return &v }
	for want, r := range map[string]store.ListCollectionsRow{
		"pausado":    {Enabled: false, LastStatus: "error"},
		"falhou":     {Enabled: true, LastStatus: "error", LastBackupAt: at(-1)},
		"sem_backup": {Enabled: true, LastStatus: "pending"},
		"atrasado":   {Enabled: true, LastStatus: "success", LastBackupAt: at(-72), NextBackupAt: at(-1)},
		"em_dia":     {Enabled: true, LastStatus: "success", LastBackupAt: at(-72), NextBackupAt: at(96)},
	} {
		if got := toCollectionJSON(r, now).Status; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if c := toCollectionJSON(store.ListCollectionsRow{AlertSnoozeUntil: at(-1)}, now); c.SnoozedUntil != nil {
		t.Error("an old silence still shows")
	}
}

func TestDeviceShowsHowItIsCollected(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO public.nodes(name, vendor, ip, port, enabled, last_status, last_backup_at) VALUES ('core-01', 'mikrotik', '192.0.2.1', 22, true, 'success', now())`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO devices(name, role, node_id) VALUES ('core-01', 'core', 1), ('Operadora', 'outro', NULL)`); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Items []deviceJSON `json:"items"`
	}
	mustDecodeJSON(t, c.do("GET", "/api/devices", "").Body.Bytes(), &out)
	if len(out.Items) != 2 {
		t.Fatalf("got %d devices", len(out.Items))
	}
	for _, d := range out.Items {
		if d.Name == "Operadora" {
			if d.Collection != nil {
				t.Error("a manual device has a collection")
			}
		} else if d.Collection == nil || d.Collection.IP != "192.0.2.1" || d.Collection.Status != "em_dia" || d.LastBackupAt == nil {
			t.Errorf("collection of %s: %+v, last backup %v", d.Name, d.Collection, d.LastBackupAt)
		}
	}
}
