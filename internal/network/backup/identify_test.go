package backup

import (
	"bytes"
	"testing"

	"mimic/internal/network/store"
)

func TestIdentity(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  identity
	}{
		{"# jun/15/2026 09:14:22 by RouterOS 6.49.13\n# model = CCR1036-8G-2S+\n# serial number = EXAMPLE1\n/system identity\nset name=\"edge 01\"", identity{"mikrotik", "edge 01", "EXAMPLE1", "CCR1036-8G-2S+", "6.49.13"}},
		{"!Software Version V200R022C00SPC500\n#\nsysname switch", identity{"huawei", "switch", "", "", "V200R022C00SPC500"}},
		{"[MA5800V100R021: 6800]\nsysname olt", identity{"huawei_olt", "olt", "", "MA5800", "V100R021"}},
		{"version 15.2\nhostname edge", identity{"cisco", "edge", "", "", "15.2"}},
		{"set system host-name jun", identity{"juniper", "jun", "", "", ""}},
		{"!\nVersion 5.5R10\n\nip vrouter \"trust-vr\"\nexit\nhostname \"cgnat-lab\"\n", identity{"hillstone", "cgnat-lab", "", "", "5.5R10"}},
		{"whitelist add phy-id FHTT00000001 type HG6145 slot 1 pon 1 onuid 1", identity{"fiberhome", "", "", "", ""}},
		{"interface gpon 0/1\n description OLT-FIBERHOME", identity{"huawei_olt", "", "", "", ""}},
		{"# unknown\nhostname abc", identity{"", "abc", "", "", ""}},
	} {
		if got := identify(tc.input); got != tc.want {
			t.Errorf("got %+v want %+v", got, tc.want)
		}
	}
}

func TestHeaderDigest(t *testing.T) {
	for _, headers := range [][2]string{
		{"# jun/15/2026 09:14:22 by RouterOS 6.49.13", "# jul/10/2026 10:00:00 by RouterOS 6.49.13"},
		{"# 2026-01-01 09:14:22 by RouterOS 7.16", "# 2026-01-02 10:00:00 by RouterOS 7.16"},
		{"<h>display current-configuration\n2026-01-01 01:00:00-03:00\n!Software Version X\n!Last configuration was updated at 01:00", "<h>display current-configuration\n2026-01-02 02:00:00-03:00\n!Software Version X\n!Last configuration was updated at 02:00"},
	} {
		if !bytes.Equal(digest(cleanLines(headers[0]+"\nabc")), digest(cleanLines(headers[1]+"\nabc"))) {
			t.Fatal("volatile date affected digest")
		}
	}
	for _, pair := range [][2]string{
		{"# 2026-01-01 09:14:22 by RouterOS 7.16", "# 2026-01-01 09:14:22 by RouterOS 7.17"},
		{"sysname edge\n!Last configuration A", "sysname edge\n!Last configuration B"},
		{"a\n\nb", "a\nb"},
	} {
		if bytes.Equal(digest(cleanLines(pair[0])), digest(cleanLines(pair[1]))) {
			t.Fatal("lost meaningful change")
		}
	}
}

func TestSerialConflict(t *testing.T) {
	options := []store.BackupDeviceOptionsRow{{ID: 1, Name: "a", Serial: "test1"}, {ID: 2, Name: "b", Serial: "test2"}}
	id, create, refs := match(identity{hostname: "a", serial: "test3"}, "a.txt", options)
	if id != nil || create || len(refs) != 1 {
		t.Fatal("serial conflict silently assigned")
	}
}

func TestSuggestRole(t *testing.T) {
	for name, want := range map[string]string{
		"core-01": "core", "BORDA_SP": "borda", "bng01": "bng", "cgnat-1": "cgnat", "OLT Centro": "olt", "sw-agg-01": "switch",
		"radio-01": "outro", "score-9": "outro", "ne-core-01": "core", "sw-core-01": "outro", "": "outro",
	} {
		if got := SuggestRole(name); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
}
