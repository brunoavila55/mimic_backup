package vendors

import (
	"strings"
	"testing"
)

func TestMikroTikQueryAccepts(t *testing.T) {
	d := &MikroTikDriver{}
	for in, want := range map[string]string{
		"/ip address print": "",
		"/ip/address/print": "/ip address print",
		"/ip/address print": "/ip address print",
		" /interface print stats where name=\"sfp 1\" and running ":         `/interface print stats where name="sfp 1" and running`,
		"/ip route print count-only":                                        "",
		"/ip route print detail where 192.0.2.1 in dst-address":             "",
		"/ipv6 route print where dst-address=2001:db8::/32":                 "",
		"/routing route print where bgp && dst-address=0.0.0.0/0":           "",
		"/ppp active print where name~\"^cliente\" or uptime<1h":            "",
		"/interface print proplist=name,rx-byte":                            "",
		"/interface monitor-traffic ether1 once":                            `/interface monitor-traffic "ether1" once`,
		"/interface/ethernet/monitor numbers=\"sfp 1\" once":                `/interface ethernet monitor "sfp 1" once`,
		"/system resource monitor once":                                     "",
		"/ping 192.0.2.1":                                                   "/ping address=192.0.2.1 count=5",
		"/tool ping address=2001:db8::1 count=10 size=1500 do-not-fragment": "/ping address=2001:db8::1 count=10 size=1500 do-not-fragment",
		"/tool/traceroute 192.0.2.1":                                        "/tool traceroute address=192.0.2.1 count=1",
	} {
		if want == "" {
			want = in
		}
		if got, err := d.CheckQuery(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
}

func TestMikroTikQueryRefuses(t *testing.T) {
	d := &MikroTikDriver{}
	for _, in := range strings.Split(strings.TrimSpace(`
/system reboot
/system/reboot
/system reboot print
/system shutdown
/interface set print
/interface set print disabled=yes
/interface disable ether1
/interface ethernet reset-counters print
/ip address add address=192.0.2.1/24 interface=ether1
/ip address remove print
/ip address
ip address print
print
/export
/import file.rsc
/tool fetch url=http://192.0.2.1/
/tool bandwidth-test 192.0.2.1
/tool flood-ping 192.0.2.1
/tool sniffer start
/system script print
/system script run x
/system scheduler print
/ppp secret print
/user print
/radius print
/snmp community print
/ip ipsec identity print
/interface wireguard print
/interface wireless security-profiles print
/file print
/log print
/ip address pr
/ip address print; /system reboot
/ip address print where [/system reboot]
/ip address print where name="$[/system reboot]"
/ip address print where (1=1)
/ip address print where name=$x
/ip address print where name="a\\" reboot"
/ip address print where a=b"c"
/ip address print where name="a"b"c"
/ip address print do={/system reboot}
/ip address print file=x
/ip address print where file=x
/ip address print where interface=ether1 file=x
/ip address print append
/ip address print follow
/interface print interval=1
/interface print where
/interface print where running and
/interface print where and running
/interface print where /system
/interface print where :put
/interface print where comment~"senha a"
/interface print proplist=name,comment
/interface pppoe-client print
/ppp active print where password~"^a"
/ip route print
/ip route print detail
/ppp active print
/ip firewall connection print
/interface monitor-traffic ether1
/interface monitor-traffic ether1 once duration=10
/interface monitor-traffic ether1 once file=x
/interface monitor-traffic once
/interface monitor-traffic ether1 ether2 once
/interface ethernet cable-test ether1 once
/ping
/ping host.example.com
/ping 192.0.2.1 count=1000
/ping 192.0.2.1 count=1 count=2
/ping 192.0.2.1 interval=10ms
/ping 192.0.2.1 192.0.2.2
/ping 192.0.2.1 interface=a;b
/tool traceroute 192.0.2.1 count=0
/tool traceroute 192.0.2.1 duration=1d
/system resource monitor
/system resource monitor cpu once
:put 1
/ip address print # x
`), "\n") {
		if got, err := d.CheckQuery(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
	for _, in := range []string{"", " ", "/ip address print\n/system reboot", "/ip address print\r/system reboot", "/ip address\tprint", "/ip address print\x00", "/ip address\u00a0print", "/ping " + strings.Repeat("1", 500), "/ip address print where name=\"a"} {
		if got, err := d.CheckQuery(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

func TestMikroTikReadOnlyUser(t *testing.T) {
	d := &MikroTikDriver{}
	const read = `0 name=read policy=local,telnet,ssh,reboot,read,test,winbox,password,web,sniff,sensitive,api,romon,rest-api,!ftp,!write,!policy skin=default`
	for name, tc := range map[string]struct {
		login, user, group string
		ok                 bool
	}{
		"read":        {"mimic", "0 name=mimic group=read address=", read, true},
		"options":     {"mimic+ct80w", "0 name=mimic group=read", read, true},
		"broken line": {"mimic", "0 name=mimic group=read", strings.Replace(read, ",!ftp", ",\r\n   !ftp", 1), true},
		"full":        {"mimic", "0 name=mimic group=full", strings.Replace(read, "!write", "write", 1), false},
		"ftp":         {"mimic", "0 name=mimic group=x", strings.Replace(read, "!ftp", "ftp", 1), false},
		"policy":      {"mimic", "0 name=mimic group=x", strings.Replace(read, "!policy", "policy", 1), false},
		"cut":         {"mimic", "0 name=mimic group=read", "0 name=read policy=local,read", false},
		"radius":      {"mimic", "", read, false},
		"no group":    {"mimic", "0 name=mimic group=read", "", false},
		"two users":   {"mimic", "0 name=mimic group=read\n1 name=mimic group=full", read, false},
		"injection":   {`x" or name~"`, "0 name=mimic group=read", read, false},
		"bad group":   {"mimic", `0 name=mimic group="a[b]"`, read, false},
	} {
		err := d.CheckReadOnly(tc.login, func(command string) (string, error) {
			if strings.HasPrefix(command, "/user group") {
				return tc.group, nil
			}
			return tc.user, nil
		})
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
