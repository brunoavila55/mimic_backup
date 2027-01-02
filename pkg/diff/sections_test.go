package diff

import (
	"fmt"
	"testing"
)

func TestSections(t *testing.T) {
	for _, tc := range []struct{ name, left, right, want string }{
		{"routeros", "/ip address\nadd address=192.0.2.1/30\n/user\nset admin comment=a\n/ip route\nadd gateway=1\n", "/ip address\nadd address=192.0.2.5/30\n/user\nset admin comment=a\n/ip route\nadd gateway=2\n", "[/ip address /ip route]"},
		{"routeros one line", "/ip dns set servers=192.0.2.1\n", "/ip dns set servers=192.0.2.2\n", "[/ip dns]"},
		{"huawei", "interface GigabitEthernet0/0/1\n description a\n#\naaa\n local-user x password cipher AAA\n#\n", "interface GigabitEthernet0/0/1\n description b\n#\naaa\n local-user x password cipher BBB\n#\n", "[interface GigabitEthernet0/0/1 aaa]"},
		{"no value leaves", "snmp-agent community read SEGREDO\n", "snmp-agent community read OUTRO\n", "[snmp-agent]"},
		{"removed section", "/queue simple\nadd name=a\n/user\n", "/user\n", "[/queue simple]"},
		{"equal", "/user\n", "/user\n", "[]"},
	} {
		if got := fmt.Sprint(Sections(GenerateDiff(tc.left, tc.right).UnifiedRows)); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}
