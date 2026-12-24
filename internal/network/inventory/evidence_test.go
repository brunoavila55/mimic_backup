package inventory

import "testing"

func TestEvidence(t *testing.T) {
	text := continuation.ReplaceAllString("name=\"core \\\n    north\" ip address 192.0.2.1 255.255.255.252\nvlan 10 to 20 30-50\n2001:db8::1/64", "")
	for _, value := range []string{"core north", "192.0.2.1/30", "192.0.2.1", "15", "49", "2001:db8:0::1/64"} {
		if !present(text, value, true) {
			t.Errorf("missing %q", value)
		}
	}
	for _, value := range []string{"core south", "192.0.2.1/24", "192.0.2.11", "25", "5", "2001:db8::1/48"} {
		if present(text, value, true) {
			t.Errorf("unexpected %q", value)
		}
	}
	if present("ether1ether1", "ether1", false) || present("ether10", "ether1", false) || present("ether1", "ether", false) {
		t.Fatal("substring accepted")
	}
	for _, attrs := range []map[string]any{
		{"out_interface": "ether9"}, {"vlan_id": float64(99)}, {"rotas": []any{map[string]any{"destino": "198.51.100.1"}}},
	} {
		if attributesPresent(text, attrs, "", false) {
			t.Fatal("unproven attribute")
		}
	}
}

func TestStoneOSSubinterfaceProvesItsVLAN(t *testing.T) {
	text := "interface aggregate1.89\n  ip address 192.0.2.1 255.255.255.252"
	if !present(text, "89", true) || !attributesPresent(text, map[string]any{"vlan_id": float64(89), "ip": "192.0.2.1/30"}, "", false) {
		t.Error("VLAN of the subinterface refused")
	}
	if present(text, "8", true) || present(text, "1", true) || present(text, "89", false) || present("interface GigabitEthernet0/0/1.89", "89", true) {
		t.Error("unproven VLAN accepted")
	}
}
