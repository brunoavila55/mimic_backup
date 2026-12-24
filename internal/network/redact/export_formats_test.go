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
