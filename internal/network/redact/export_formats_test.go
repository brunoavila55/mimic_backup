package redact

import (
	"strings"
	"testing"
)

func TestExportFormats(t *testing.T) {
	for _, s := range []string{
		`set security.passphrase="Synthetic678!"`,
		`add comment="senha: Synthetic678!"`,
		`add source="{\"password\":\"Synthetic678!\"}"`,
		`{"password":"Synthetic678!"}`,
		`snmp-agent usm-user v3 ana authentication-mode sha2-256 cipher Synthetic678!`,
		`/tool fetch url="https://example.invalid/hook?access_token=Synthetic678!"`,
		`radius-server shared-key cipher Synthetic678!`,
		`ip ipsec pre-shared-key cipher Synthetic678!`,
		`add comment="Authorization: Bearer Synthetic678!"`,
		`/interface wifi security add passphrase=Synthetic678!`,
		`/user add password="São Paulo Synthetic678!"`,
	} {
		g := New([]byte("test")).Apply([]string{s}, nil)
		if strings.Contains(g.Lines[0], "Synthetic678!") {
			t.Errorf("not masked %s suspicions=%d", s, len(g.Suspicions))
		}
		if len(g.Suspicions) > 0 {
			t.Errorf("masked value still flagged: %s", g.Lines[0])
		}
	}
}

// Each line carries the same value in a format some brand or person uses.
func TestCredentialFormats(t *testing.T) {
	const secret = "Kx9vQ2pLm"
	for _, s := range []string{
		`:global pw "$"`, `:local wifiPass "$"`, `add comment="senha do cliente $"`, `add comment="login joao/$"`, `add comment="pw: $"`,
		`add comment="trocar a senha antiga de $ para $" disabled=no`, `description senha provisoria $`, `add comment=senha-$ disabled=no`,
		` md5-password cipher 192.0.2.1 $`, ` snmp-agent usm-user v3 u authentication-mode sha $ privacy-mode aes128 $`,
		` ont add 0 1 sn-auth "48575443" loid-auth $ always-on`, ` ont add 1 1 loid-auth l1 checkcode-auth $`,
		` ont ipconfig 0 1 pppoe username u $`, ` terminal user name root $`,
		`snmp-server host 192.0.2.1 version 2c $`, `snmp-server host 192.0.2.1 $`, `set psksecret ENC $`, `set passwd ENC $`,
		`wpa_passphrase=$`, `admin_pass=$`, `adminPass=$`, `ADMIN_PASS=$`, `adminPassword=$`, `userPassword: $`, `radius_secret=$`,
		`snmp.rocommunity=$`, `rocommunity $`, `rwcommunity $ 192.0.2.0/24`, `snmpCommunity=$`, `<password>$</password>`,
		`<adminPassword type="x">$</adminPassword>`, `"db_password": "$"`,
	} {
		line := strings.ReplaceAll(s, "$", secret)
		g := New([]byte("test")).Apply([]string{line}, nil)
		if strings.Contains(g.Lines[0], secret) {
			t.Errorf("not masked: %s (suspicions=%d)", g.Lines[0], len(g.Suspicions))
		}
	}
}

func TestOrdinaryLinesStayReadable(t *testing.T) {
	for _, s := range []string{
		`/ip firewall mangle add action=mark-connection chain=prerouting new-connection-mark=c passthrough=yes`,
		`add bgp-communities=65000:100 comment="Cliente Centro" name=out`, `set-bgp-community=65000:1`,
		` snmp-agent target-host host-name nms`, ` password-policy`, `add name=joao profile=plano-100M comment="Rua das Flores 10"`,
		`description Uplink core-01 sfp-sfpplus1`, ` authentication-mode aaa`, `ont add 0 1 sn-auth "4857544312345678" omci`,
		`add public-key="aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789+/ABCD0="`, `add action=accept chain=input src-address-list=GERENCIA`,
	} {
		g := New([]byte("test")).Apply([]string{s}, nil)
		if g.Lines[0] != s || len(g.Suspicions) > 0 {
			t.Errorf("changed: %s -> %s %v", s, g.Lines[0], g.Suspicions)
		}
	}
}

// Nothing after the first part of a value may stay visible.
func TestWholeValueIsMasked(t *testing.T) {
	for _, s := range []string{
		`password cipher Ab1;$`, `password simple Ab1'$`, `password 0 Ab1"$`, `enable secret 0 Ab1;$`, `api-token=Ab1&$`,
		` snmp-agent community read cipher Ab1;$`, `set password=Ab1\;$`, `password plain $`,
		`ntp authentication-key 1 md5 $`, `ntp authentication-key 1 md5 $ 7`, `area 0 authentication-mode md5 1 plain $`,
		`isis authentication-mode simple plain $`, `standby 1 authentication $`, `standby 1 authentication md5 key-string $`,
		`standby 1 authentication md5 key-string 7 $`, `vrrp 1 authentication text $`,
		`snmp-server user u g v3 auth sha $ priv aes 128 $`, `snmp-server user u g auth md5 $ priv $ localizedkey`,
		`crypto isakmp key $ address 192.0.2.1`, `tacacs-server host 192.0.2.1 key 7 $`,
	} {
		for _, secret := range []string{"Kx9vQ2pLm", "84720193"} {
			line := strings.ReplaceAll(s, "$", secret)
			e := New([]byte("test"))
			g := e.Apply([]string{line}, nil)
			if strings.Contains(g.Lines[0], secret) || len(g.Suspicions) > 0 {
				t.Errorf("%s -> %s (suspicions=%d)", line, g.Lines[0], len(g.Suspicions))
			}
			if again := e.Apply(g.Lines, nil); again.Lines[0] != g.Lines[0] {
				t.Errorf("not idempotent: %s -> %s", g.Lines[0], again.Lines[0])
			}
		}
	}
}

func TestHillstoneSecretsAreMaskedWithoutFalseAlarms(t *testing.T) {
	const secret = "Kx9vQ2pLm+w8Zr/TjY="
	for _, s := range []string{
		`  password $`, `  key "$" `, `  value "$" `, `  pre-share "$"`, `  secret "$"`, `  login-password $`,
		`snmp-server host 192.0.2.0/24 version 2c community $ ro`, `snmp-server trap-host 192.0.2.9 version 2c community $`,
		`snmp-server user u group g v3 auth-protocol sha $ enc-protocol aes $`,
	} {
		line := strings.ReplaceAll(s, "$", secret)
		e := New([]byte("test"))
		g := e.Apply([]string{line}, nil)
		if strings.Contains(g.Lines[0], secret) || !strings.Contains(g.Lines[0], "[SEGREDO:") || len(g.Suspicions) > 0 {
			t.Errorf("%s -> %s (suspicions=%d)", line, g.Lines[0], len(g.Suspicions))
		}
		if again := e.Apply(g.Lines, nil); again.Lines[0] != g.Lines[0] {
			t.Errorf("not idempotent: %s -> %s", g.Lines[0], again.Lines[0])
		}
	}
	plain := []string{
		`isakmp proposal "psk-sha256-aes128-g2"`, `  isakmp-proposal "psk-md5-3des-g2"`, `  password-last-change 1700000000`,
		`pki trust-domain "trust_domain_ssl_proxy_rsa_4096"`, `  keypair "Default-Key-2048"`, `  icmp-unreachable-session-keep`,
		`  dashboard-query-group "hillstone-dashboard-query-group" user "hillstone"`,
	}
	if g := New([]byte("test")).Apply(plain, nil); strings.Join(g.Lines, "\n") != strings.Join(plain, "\n") || len(g.Suspicions) > 0 {
		t.Errorf("changed: %q suspicions=%+v", g.Lines, g.Suspicions)
	}
}

func TestFiberHomeSecretsAreMasked(t *testing.T) {
	const secret = "Senha9x7Kp"
	for _, s := range []string{
		"onu wan-cfg 1 index 1 mode internet type route 100 0 nat enable qos disable dsp pppoe proxy disable cliente01 $ null auto active enable",
		"set wancfg sl 2 16 2 ind 1 mode inter ty r 600 0 nat en qos dis qinq dis 33024 65535 1 dsp pppoe pro dis cliente01 $ null auto active en",
		"onu wifi connection 1 serv-no 1 index 1 ssid enable CASA hide disable authmode wpa2psk encrypt-type aes wpakey $ interval 0 radius-serv ipv4 192.0.2.1 port 1812 pswd $",
		"onu wifi connection 1 index 1 ssid enable CASA hide disable authmode shared encrypt-type wep wep-length 40bit key-index 1 wep-key $ $ $ $ wifi-connect-num 8",
		"set snmp community readonly $", "set snmp community readwrite $", "terminal user name ana $", "user add ana login-password $",
		"user role ana admin enable-password $", "whitelist add logic-id cliente01 checkcode $ slot 1", "set whitelist phy_addr address FHTT00000001 password $ action add",
		"ngn voice 1 sip-user-name 1000 sip-user-password $ user-index 1", "upload ftp config 192.0.2.5 ana $ olt.txt", "upload program config olt.bin ftp 192.0.2.5 ana $",
	} {
		line := strings.ReplaceAll(s, "$", secret)
		e := New([]byte("test"))
		g := e.Apply([]string{line}, nil)
		if strings.Contains(g.Lines[0], secret) || strings.Count(g.Lines[0], "[SEGREDO:") != strings.Count(s, "$") || len(g.Suspicions) > 0 {
			t.Errorf("%s -> %s (suspicions=%+v)", line, g.Lines[0], g.Suspicions)
		}
		if again := e.Apply(g.Lines, nil); again.Lines[0] != g.Lines[0] {
			t.Errorf("not idempotent: %s -> %s", g.Lines[0], again.Lines[0])
		}
	}
	// An unknown layout waits for a person.
	if g := New([]byte("test")).Apply([]string{"onu wan-cfg 1 index 1 dsp pppoe cliente01 " + secret}, nil); len(g.Suspicions) == 0 {
		t.Error("unknown PPPoE layout was not flagged")
	}
	plain := "onu wan-cfg 1 index 1 mode internet type route 1 1 nat enable qos disable dsp dhcp entries 1 fe1"
	if g := New([]byte("test")).Apply([]string{plain}, nil); g.Lines[0] != plain || len(g.Suspicions) > 0 {
		t.Errorf("changed: %+v", g)
	}
}
