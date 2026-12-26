package ipam

import (
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
)

func ports(c Config) string {
	var out []string
	for _, p := range c.Ports {
		for _, a := range p.Addresses {
			out = append(out, p.Name+"="+a.Prefix.String()+"("+a.Comment+"|"+p.Comment+")")
		}
	}
	return strings.Join(out, "; ")
}

func TestParseFixtures(t *testing.T) {
	for file, want := range map[string][]string{
		"mikrotik_v6/borda-01.txt":    {"sfp-sfpplus1=192.0.2.17/30(PtP ne-core-01|", "vlan99-mgmt=192.0.2.194/26(Gerencia VLAN 99|", "loopback0=2001:db8:0:1::1/128"},
		"huawei_vrp/ne-core-01.txt":   {"100GE0/1/0=192.0.2.18/30(|Link borda-01 sfp-sfpplus1)", "100GE0/1/2=198.51.100.6/30", "100GE0/1/1=2001:db8:2::1/64"},
		"huawei_switch/sw-agg-01.txt": {"Vlanif99=192.0.2.197/26(|Interface de gerencia)", "LoopBack0=192.0.2.5/32"},
		"huawei_olt/olt-01.txt":       {"vlanif99=192.0.2.198/26", "loopback0=192.0.2.6/32"},
	} {
		raw, err := os.ReadFile("../testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		got := ports(Parse(string(raw)))
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: missing %s in %s", file, w, got)
			}
		}
	}
}

func TestParseHillstoneAndOneLineRouterOS(t *testing.T) {
	c := Parse("interface aggregate1.100\n  zone  \"trust\"\n  ip address 198.51.100.1 255.255.255.252\n  description \"PPPoE SG\"\nexit\nip vrouter \"trust-vr\"\n  ip route 0.0.0.0/0 198.51.100.2\nexit")
	if got := ports(c); got != "aggregate1.100=198.51.100.1/30(|PPPoE SG)" {
		t.Error(got)
	}
	c = Parse("/interface ethernet set [ find default-name=ether1 ] comment=\"Link \\\n    \\\"POP\\\" 2\" name=e1\n/ip address add address=192.0.2.1/30 disabled=yes interface=e1")
	if got := ports(c); got != `e1=192.0.2.1/30(|Link "POP" 2)` {
		t.Error(got)
	}
}

func TestFindMentions(t *testing.T) {
	for text, want := range map[string]string{
		"dst=198.51.100.0/24,192.0.2.7":                "198.51.100.0/24 192.0.2.7/32",
		"network 192.0.2.0 0.0.0.63":                   "192.0.2.0/26",
		"permit ip source 192.0.2.9 0.0.0.0":           "192.0.2.9/32",
		"network 192.0.2.0 mask 255.255.255.0":         "192.0.2.0/24",
		"permit 198.51.100.0 22":                       "198.51.100.0/22",
		"peer 192.0.2.9 24":                            "192.0.2.9/32",
		"ranges=203.0.113.128-203.0.113.250":           "203.0.113.128 a 203.0.113.250",
		"version 7.16.2 V1.192.0.2.1 1.2.3.4.5":        "",
		"at 09:14:22 mac AA:BB:CC:DD:EE:FF":            "",
		"prefix=2001:db8:2000:100::/48 gw 2001:db8::1": "2001:db8:2000::/48 2001:db8::1/128",
	} {
		var got []string
		for _, r := range findMentions(text, false) {
			got = append(got, r.String())
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: got %v, want %s", text, got, want)
		}
	}
	if r := findMentions("section 0 192.0.2.10 192.0.2.20", true); len(r) != 1 || r[0].To.String() != "192.0.2.20" {
		t.Error(r)
	}
}

func TestPlan(t *testing.T) {
	core := device{id: 1, name: "core", config: Parse("interface A\n ip address 192.0.2.1 30\n#\ninterface LAN\n ip address 192.0.2.65 26\n#\nip route-static 192.0.2.128 26 192.0.2.2\nip route-static 192.0.2.0 24 NULL0\nip route-static 0.0.0.0 0 203.0.113.1\nntp 192.0.2.10\nntp 192.0.2.70")}
	base := netip.MustParsePrefix("192.0.2.0/24")
	reserved := Entry{Range: prefixRange(netip.MustParsePrefix("192.0.2.32/28")), Kind: "reserva", Name: "novo"}
	p := plan(base, []device{core}, []Entry{reserved})
	var got []string
	for _, e := range p.Entries {
		got = append(got, e.Kind+" "+e.String())
	}
	// The aggregate route covers everything and the mention inside the LAN is already known.
	want := []string{"interface 192.0.2.0/30", "citado 192.0.2.10/32", "reserva 192.0.2.32/28", "interface 192.0.2.64/26", "rota 192.0.2.128/26"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
	if !p.IsFree(netip.MustParsePrefix("192.0.2.192/26")) || p.IsFree(netip.MustParsePrefix("192.0.2.8/29")) || p.IsFree(base) {
		t.Error("wrong free blocks", p.Free)
	}
	if f := p.FreeBlocks(30, 2); len(f) != 2 || f[0].String() != "192.0.2.4/30" || f[1].String() != "192.0.2.12/30" {
		t.Error("smallest holes come first", f)
	}
	if f := p.FreeBlocks(24, 5); len(f) != 0 {
		t.Error(f)
	}

	// A route to nowhere and what repeats it leave the block free.
	edge := device{id: 2, name: "edge", config: Parse("ip route-static 192.0.2.0 25 NULL0\nip route-static 192.0.2.128 26 NULL0\nbgp 64500\n network 192.0.2.0 255.255.255.128\nip ip-prefix X permit 192.0.2.128 26")}
	ros := device{id: 3, name: "ros", config: Parse("/ip route\nadd blackhole dst-address=192.0.2.192/27\nadd dst-address=192.0.2.224/27 type=blackhole")}
	if e := plan(base, []device{edge, ros}, nil); len(e.Entries) != 4 || len(e.Free) != 1 || e.Entries[0].Kind != "agregado" {
		t.Error(e)
	}

	// Opening the subnet itself shows each host, without the network and broadcast addresses.
	lan := plan(netip.MustParsePrefix("192.0.2.64/26"), []device{core}, nil)
	if lan.FreeBlocks(32, 1)[0].String() != "192.0.2.71/32" || len(lan.Entries) != 4 {
		t.Error(lan.Entries, lan.Free)
	}
	for _, used := range []string{"192.0.2.64/32", "192.0.2.65/32", "192.0.2.70/32", "192.0.2.127/32"} {
		if lan.IsFree(netip.MustParsePrefix(used)) {
			t.Error(used, "is not free")
		}
	}
	// The limits of the address space do not overflow.
	for _, b := range []string{"0.0.0.0/0", "255.255.255.255/32", "::/0", "2001:db8::/32"} {
		if e := plan(netip.MustParsePrefix(b), nil, nil); len(e.Free) != 1 || e.UsedPercent != 0 {
			t.Error(b, e)
		}
	}
}
