package topology

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/audit"
	"mimic/internal/network/testdb"
)

func seedUserAndDevices(t *testing.T, db *pgxpool.Pool, names ...string) (int64, []int64) {
	t.Helper()
	ctx := context.Background()
	var userID int64
	if err := db.QueryRow(ctx,
		`INSERT INTO public.users(username) VALUES ('noc') RETURNING id`,
	).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, len(names))
	for i, name := range names {
		if err := db.QueryRow(ctx,
			`INSERT INTO devices (name, role) VALUES ($1, 'core') RETURNING id`, name,
		).Scan(&ids[i]); err != nil {
			t.Fatal(err)
		}
	}
	return userID, ids
}

func insertBackup(t *testing.T, db *pgxpool.Pool, userID, deviceID int64, version int, released bool) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	if err := db.QueryRow(ctx, `
		INSERT INTO backups (device_id, version, filename, vendor, uploaded_by, sha256, original_encrypted, masked_text, line_count, mcp_liberado)
		VALUES ($1, $2, 'cfg.txt', 'mikrotik', $3, '\x01', '\x02', 'line1', 1, $4)
		RETURNING id
	`, deviceID, version, userID, released).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func insertInventory(t *testing.T, db *pgxpool.Pool, backupID int64, kind, name, attrs string, line int) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `
		INSERT INTO inventory_items (backup_id, kind, name, attributes, line_start, line_end)
		VALUES ($1, $2, $3, $4::jsonb, $5, $5)
	`, backupID, kind, name, attrs, line); err != nil {
		t.Fatal(err)
	}
}

func TestLinksCanonicalDuplicatesAndPromotion(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	userID, devs := seedUserAndDevices(t, db, "core-01", "borda-01")
	svc := New(db)
	act := audit.Actor{UserID: userID}

	// Same device is rejected.
	if _, err := svc.CreateLink(ctx, act, LinkInput{DeviceA: devs[0], DeviceB: devs[0]}); !errors.Is(err, ErrSameDevice) {
		t.Fatalf("expected ErrSameDevice, got %v", err)
	}

	// Reversed order B->A stores canonical A->B with swapped, trimmed interfaces.
	l1, err := svc.CreateLink(ctx, act, LinkInput{
		DeviceA: devs[1], DeviceB: devs[0],
		InterfaceA: " sfp-b1 ", InterfaceB: " sfp-a1 ",
		Kind: "fibra", Role: "principal",
	})
	if err != nil {
		t.Fatalf("create link: %v", err)
	}
	if l1.DeviceAID != devs[0] || l1.DeviceBID != devs[1] || l1.InterfaceA != "sfp-a1" || l1.InterfaceB != "sfp-b1" {
		t.Fatalf("unexpected canonical link: %+v", l1)
	}

	// A->B with same interfaces is duplicate.
	if _, err := svc.CreateLink(ctx, act, LinkInput{
		DeviceA: devs[0], DeviceB: devs[1], InterfaceA: "sfp-a1", InterfaceB: "sfp-b1",
	}); !errors.Is(err, ErrDuplicateLink) {
		t.Fatalf("expected ErrDuplicateLink, got %v", err)
	}

	// Different interfaces on the same pair are allowed.
	if _, err := svc.CreateLink(ctx, act, LinkInput{
		DeviceA: devs[0], DeviceB: devs[1], InterfaceA: "sfp-a2", InterfaceB: "sfp-b2",
	}); err != nil {
		t.Fatalf("second link on different interfaces failed: %v", err)
	}

	// Two links without interfaces on the same pair: second is duplicate.
	noIf, err := svc.CreateLink(ctx, act, LinkInput{DeviceA: devs[0], DeviceB: devs[1]})
	if err != nil {
		t.Fatalf("interface-less link failed: %v", err)
	}
	if _, err := svc.CreateLink(ctx, act, LinkInput{DeviceA: devs[1], DeviceB: devs[0]}); !errors.Is(err, ErrDuplicateLink) {
		t.Fatalf("expected duplicate for interface-less link, got %v", err)
	}

	// Rejecting then creating manually promotes rejected back to confirmada.
	if _, err := svc.RejectLink(ctx, act, noIf.ID); err != nil {
		t.Fatalf("reject link: %v", err)
	}
	// A suggestion for that rejected pair+interfaces must fail as duplicate.
	if _, err := svc.CreateLink(ctx, act, LinkInput{
		DeviceA: devs[0], DeviceB: devs[1], Origin: "deduzida", Status: "sugerida",
	}); !errors.Is(err, ErrDuplicateLink) {
		t.Fatalf("expected rejected link to block suggestion, got %v", err)
	}
	// Manual creation promotes rejected -> confirmada.
	promoted, err := svc.CreateLink(ctx, act, LinkInput{
		DeviceA: devs[1], DeviceB: devs[0], Kind: "radio", Role: "backup", Note: "recriada",
	})
	if err != nil {
		t.Fatalf("promote rejected link: %v", err)
	}
	if promoted.ID != noIf.ID || promoted.Status != "confirmada" || promoted.Kind != "radio" || promoted.Role != "backup" {
		t.Fatalf("unexpected promoted link: %+v", promoted)
	}

	// CompleteLink fills only empty fields and never overwrites filled fields or downgrades status.
	cap10g := int64(10000)
	completed, err := svc.CompleteLink(ctx, act, l1.ID, LinkInput{
		DeviceA: devs[1], DeviceB: devs[0],
		InterfaceA: "other-b", InterfaceB: "other-a",
		Kind: "cabo", CapacityMbps: &cap10g, Note: "preenchido", Status: "sugerida",
	})
	if err != nil {
		t.Fatalf("complete link: %v", err)
	}
	if completed.InterfaceA != "sfp-a1" || completed.InterfaceB != "sfp-b1" || completed.Kind != "fibra" || completed.Status != "confirmada" {
		t.Fatalf("CompleteLink overwrote filled fields: %+v", completed)
	}
	if completed.CapacityMbps == nil || *completed.CapacityMbps != 10000 || completed.Note != "preenchido" {
		t.Fatalf("CompleteLink did not fill empty fields: %+v", completed)
	}

	var auditCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount < 5 {
		t.Fatalf("expected audit entries for link mutations, got %d", auditCount)
	}
}

func TestPathsOrderHopsAndMissingLinks(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	userID, devs := seedUserAndDevices(t, db, "core-sp", "borda-sp", "operadora-a", "operadora-b")
	svc := New(db)
	act := audit.Actor{UserID: userID}

	// Consecutive repeated device must fail.
	if _, err := svc.CreatePath(ctx, act, PathInput{
		Name: "Invalido", Kind: "principal", DeviceIDs: []int64{devs[0], devs[0]},
	}); !errors.Is(err, ErrConsecutiveDevice) {
		t.Fatalf("expected ErrConsecutiveDevice, got %v", err)
	}

	// Create two links between devs[0] and devs[1]: suggested principal vs confirmed backup vs confirmed principal.
	if _, err := svc.CreateLink(ctx, act, LinkInput{
		DeviceA: devs[0], DeviceB: devs[1], InterfaceA: "e1", InterfaceB: "e1",
		Role: "principal", Origin: "deduzida", Status: "sugerida",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateLink(ctx, act, LinkInput{
		DeviceA: devs[0], DeviceB: devs[1], InterfaceA: "e2", InterfaceB: "e2",
		Role: "backup", Status: "confirmada",
	}); err != nil {
		t.Fatal(err)
	}
	bestLink, err := svc.CreateLink(ctx, act, LinkInput{
		DeviceA: devs[0], DeviceB: devs[1], InterfaceA: "e3", InterfaceB: "e3",
		Role: "principal", Status: "confirmada",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Path without create_missing_links: hop 0 resolves bestLink, hop 1 has NULL link_id.
	p1, err := svc.CreatePath(ctx, act, PathInput{
		Name: "Saída 1", Kind: "principal", DeviceIDs: []int64{devs[0], devs[1], devs[2]},
	})
	if err != nil {
		t.Fatalf("create path 1: %v", err)
	}
	hops, err := svc.q.ListPathHops(ctx, p1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(hops) != 3 {
		t.Fatalf("expected 3 hops, got %d", len(hops))
	}
	if hops[0].LinkID == nil || *hops[0].LinkID != bestLink.ID {
		t.Fatalf("expected hop 0 to pick confirmed principal link %d, got %v", bestLink.ID, hops[0].LinkID)
	}
	if hops[1].LinkID != nil || hops[2].LinkID != nil {
		t.Fatalf("expected hop 1 and last hop to have nil link_id, got %v %v", hops[1].LinkID, hops[2].LinkID)
	}

	// Path with create_missing_links creates confirmed link with specified origin.
	p2, err := svc.CreatePath(ctx, act, PathInput{
		Name: "Saída 2", Kind: "principal", DeviceIDs: []int64{devs[1], devs[3]},
		CreateMissingLinks: true, Origin: "claude_code",
	})
	if err != nil {
		t.Fatalf("create path 2: %v", err)
	}
	hops2, err := svc.q.ListPathHops(ctx, p2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if hops2[0].LinkID == nil {
		t.Fatalf("expected created link on hop 0")
	}
	createdLink, err := svc.q.GetLink(ctx, *hops2[0].LinkID)
	if err != nil {
		t.Fatal(err)
	}
	if createdLink.Status != "confirmada" || createdLink.Origin != "claude_code" {
		t.Fatalf("unexpected auto-created link: %+v", createdLink)
	}

	// Reorder paths.
	if err := svc.ReorderPaths(ctx, act, []int64{p2.ID, p1.ID}); err != nil {
		t.Fatalf("reorder: %v", err)
	}
	listed, err := svc.q.ListPaths(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].ID != p2.ID || listed[1].ID != p1.ID {
		t.Fatalf("unexpected path order after reorder: %+v", listed)
	}
}

func TestSuggestHeuristicsAndSuppression(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	userID, devs := seedUserAndDevices(t, db, "core-sp", "borda-sp", "acesso-01", "sw-01", "pop")
	svc := New(db)
	act := audit.Actor{UserID: userID}

	// Current released backups for devs[0..3], plus an older version on devs[0] and an unreleased backup on devs[4].
	oldB0 := insertBackup(t, db, userID, devs[0], 1, true)
	insertInventory(t, db, oldB0, "ip", "old-ip", `{"endereco":"192.0.2.200/30","interface":"old0"}`, 1)

	b0 := insertBackup(t, db, userID, devs[0], 2, true)
	b1 := insertBackup(t, db, userID, devs[1], 1, true)
	b2 := insertBackup(t, db, userID, devs[2], 1, true)
	b3 := insertBackup(t, db, userID, devs[3], 1, true)
	b4 := insertBackup(t, db, userID, devs[4], 1, false) // not released

	// (a) IPv4 /30 p2p between core-sp and borda-sp + malformed IP tolerated.
	insertInventory(t, db, b0, "ip", "p2p-v4", `{"endereco":"192.0.2.1/30","interface":"sfp1"}`, 1)
	insertInventory(t, db, b0, "ip", "bad-ip", `{"endereco":"nao-e-ip","interface":"sfp9"}`, 2)
	insertInventory(t, db, b1, "ip", "p2p-v4", `{"endereco":"192.0.2.2/30","interface":"sfp2"}`, 1)

	// (a) IPv6 /127 p2p between borda-sp and acesso-01.
	insertInventory(t, db, b1, "ip", "p2p-v6", `{"endereco":"2001:db8:1::/127","interface":"sfp3"}`, 2)
	insertInventory(t, db, b2, "ip", "p2p-v6", `{"endereco":"2001:db8:1::1/127","interface":"ether1"}`, 1)

	// (a) /30 with 3 devices must NOT be suggested.
	insertInventory(t, db, b0, "ip", "triple", `{"endereco":"198.51.100.1/30","interface":"e10"}`, 3)
	insertInventory(t, db, b1, "ip", "triple", `{"endereco":"198.51.100.2/30","interface":"e10"}`, 3)
	insertInventory(t, db, b2, "ip", "triple", `{"endereco":"198.51.100.3/30","interface":"e10"}`, 3)

	// (b) BGP peer on shared /29 subnet between core-sp and acesso-01.
	insertInventory(t, db, b0, "ip", "ix", `{"endereco":"203.0.113.1/29","interface":"vlan100"}`, 4)
	insertInventory(t, db, b2, "ip", "ix", `{"endereco":"203.0.113.2/29","interface":"vlan200"}`, 4)
	insertInventory(t, db, b0, "peer_bgp", "bgp-acesso", `{"endereco_remoto":"203.0.113.2"}`, 5)

	// (c) Interface description on acesso-01 naming sw-01 (len 5 >= 4), plus short name "pop" (len 3 < 4) ignored,
	// plus substring "acesso-010" ignored.
	insertInventory(t, db, b2, "interface", "ether5", `{"descricao":"Uplink para SW-01 (fibra) e pop"}`, 6)
	insertInventory(t, db, b3, "interface", "ether9", `{"descricao":"Sem match com sw-01x ou acesso-010"}`, 1)

	// Unreleased backup inventory must be ignored.
	insertInventory(t, db, b4, "ip", "unrel", `{"endereco":"192.0.2.201/30","interface":"e1"}`, 1)

	created, err := svc.Suggest(ctx, act, nil)
	if err != nil {
		t.Fatalf("suggest: %v", err)
	}
	if created != 4 {
		links, _ := svc.q.ListAllLinksRaw(ctx)
		t.Fatalf("expected 4 suggestions (v4 p2p, v6 p2p, bgp, desc), got %d; links=%+v", created, links)
	}

	// Re-running Suggest produces 0 new suggestions.
	again, err := svc.Suggest(ctx, act, nil)
	if err != nil {
		t.Fatal(err)
	}
	if again != 0 {
		t.Fatalf("expected 0 duplicate suggestions on second run, got %d", again)
	}

	// Reject one suggestion and re-run Suggest: rejected suggestion must NEVER come back.
	allLinks, err := svc.q.ListAllLinksRaw(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RejectLink(ctx, act, allLinks[0].ID); err != nil {
		t.Fatal(err)
	}
	afterReject, err := svc.Suggest(ctx, act, nil)
	if err != nil {
		t.Fatal(err)
	}
	if afterReject != 0 {
		t.Fatalf("rejected suggestion came back: created=%d", afterReject)
	}

	// Pair with a confirmed interface-less link must NOT receive suggestions.
	if _, err := svc.CreateLink(ctx, act, LinkInput{DeviceA: devs[0], DeviceB: devs[3]}); err != nil {
		t.Fatal(err)
	}
	insertInventory(t, db, b0, "ip", "p2p-suppressed", `{"endereco":"192.0.2.101/30","interface":"sfp8"}`, 10)
	insertInventory(t, db, b3, "ip", "p2p-suppressed", `{"endereco":"192.0.2.102/30","interface":"sfp8"}`, 10)
	suppressed, err := svc.Suggest(ctx, act, nil)
	if err != nil {
		t.Fatal(err)
	}
	if suppressed != 0 {
		t.Fatalf("expected 0 suggestions when pair already has confirmed interface-less link, got %d", suppressed)
	}
}
