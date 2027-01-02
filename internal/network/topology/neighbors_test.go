package topology

import (
	"slices"
	"testing"

	"mimic/internal/network/audit"
	"mimic/internal/network/testdb"
)

func TestSee(t *testing.T) {
	db := testdb.New(t)
	s := New(db)
	if _, err := db.Exec(t.Context(), `INSERT INTO devices(name,hostname) VALUES ('A',''),('B','b-host'),('C',''),('D','twin'),('E','twin')`); err != nil {
		t.Fatal(err)
	}
	see := func(device int64, list ...Sighting) Seen {
		t.Helper()
		got, err := s.See(t.Context(), audit.Actor{}, device, list)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	link := func(id int64) (ports [2]string, status string, sightings int) {
		t.Helper()
		if err := db.QueryRow(t.Context(), `SELECT interface_a, interface_b, status, (SELECT count(*) FROM link_sightings WHERE link_id=l.id) FROM links l WHERE id=$1`, id).Scan(&ports[0], &ports[1], &status, &sightings); err != nil {
			t.Fatal(err)
		}
		return
	}

	// One end is a suggestion. The VLAN over the same cable, a switch in the way, an unknown one and an ambiguous name are not links.
	got := see(1, Sighting{Port: "ether1", Identity: "B-HOST", RemotePort: "ether5"}, Sighting{Port: "vlan10", Identity: "B-HOST"},
		Sighting{Port: "ether2", Identity: "C"}, Sighting{Port: "ether2", Identity: "other"}, Sighting{Port: "ether3", Identity: "stranger"}, Sighting{Port: "ether4", Identity: "twin"})
	if got.Suggested != 1 || got.Confirmed != 0 || !slices.Equal(got.Shared, []string{"ether2"}) || !slices.Equal(got.Unknown, []string{"stranger", "twin"}) {
		t.Fatalf("%+v", got)
	}
	if got := see(1, Sighting{Port: "ether1", Identity: "B-HOST", RemotePort: "ether5"}); got.Known != 1 || got.Suggested != 0 {
		t.Fatalf("again: %+v", got)
	}
	// The other end sees it too.
	if got := see(2, Sighting{Port: "ether5", Identity: "A", RemotePort: "ether1"}); got.Confirmed != 1 {
		t.Fatalf("%+v", got)
	}
	if ports, status, n := link(1); ports != [2]string{"ether1", "ether5"} || status != "confirmada" || n != 2 {
		t.Fatal(ports, status, n)
	}
	// A second cable between the same two is another link.
	if got := see(2, Sighting{Port: "ether6", Identity: "A", RemotePort: "ether9"}); got.Suggested != 1 {
		t.Fatalf("%+v", got)
	}

	// What a person wrote without ports receives them. What a person refused stays refused.
	if _, err := db.Exec(t.Context(), `INSERT INTO links(device_a_id,device_b_id,origin,status) VALUES (2,3,'usuario','confirmada'),(1,3,'deduzida','rejeitada')`); err != nil {
		t.Fatal(err)
	}
	if got := see(3, Sighting{Port: "ether1", Identity: "B", RemotePort: "ether7"}, Sighting{Port: "ether8", Identity: "A"}); got.Known != 1 || got.Suggested != 0 {
		t.Fatalf("%+v", got)
	}
	if ports, _, _ := link(3); ports != [2]string{"ether7", "ether1"} {
		t.Fatal(ports)
	}
	if ports, status, n := link(4); ports != [2]string{} || status != "rejeitada" || n != 0 {
		t.Fatal(ports, status, n)
	}
}
