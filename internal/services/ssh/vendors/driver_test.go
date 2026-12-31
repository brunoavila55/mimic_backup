package vendors

import "testing"

func TestParseTargetInterface(t *testing.T) {
	for name, want := range map[string]bool{
		"ether1": true, "<pppoe-cliente@isp>": true, "sfp-sfpplus1 (uplink)": true, "vlan.100/Saída": true,
		`a" once`: false, "$x": false, "[/x]": false, "a;b": false, "a\nb": false, `a\b`: false, "a{b}": false, " a": false,
	} {
		if _, err := ParseTarget("", name); (err == nil) != want {
			t.Errorf("%q: %v", name, err)
		}
	}
}
