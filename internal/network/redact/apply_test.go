package redact

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestGolden(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`/user add name=ana password="Ex4mple!"`, `/user add name=ana password="[SEGREDO:senha:1119b443]"`},
		{`/ppp secret add name=ana password=Ex4mple!`, `/ppp secret add name=ana password=[SEGREDO:senha:1119b443]`},
		{`/radius add secret=Ex4mple!`, `/radius add secret=[SEGREDO:senha:1119b443]`},
		{`/ip ipsec identity add secret=Ex4mple!`, `/ip ipsec identity add secret=[SEGREDO:senha:1119b443]`},
		{`/snmp community add name=Ex4mple!`, `/snmp community add name=[SEGREDO:community:1119b443]`},
		{`snmp-agent community read cipher Ex4mple!`, `snmp-agent community read cipher [SEGREDO:community:1119b443]`},
		{`add private-key="Ex4mple!" public-key=abc preshared-key=Ex4mple!`, `add private-key="[SEGREDO:chave:1119b443]" public-key=abc preshared-key=[SEGREDO:psk:1119b443]`},
		{`set wpa2-pre-shared-key=Ex4mple!`, `set wpa2-pre-shared-key=[SEGREDO:psk:1119b443]`},
		{`local-user ana password irreversible-cipher Ex4mple!`, `local-user ana password irreversible-cipher [SEGREDO:senha:1119b443]`},
		{`peer 192.0.2.1 password cipher Ex4mple!`, `peer 192.0.2.1 password cipher [SEGREDO:senha:1119b443]`},
		{`ospf authentication-mode md5 1 cipher Ex4mple!`, `ospf authentication-mode md5 1 cipher [SEGREDO:chave:1119b443]`},
		{`set tcp-md5-key=Ex4mple!`, `set tcp-md5-key=[SEGREDO:chave:1119b443]`},
		{`password 7 Ex4mple! secret 5 Ex4mple!`, `password 7 [SEGREDO:senha:1119b443] secret 5 [SEGREDO:senha:1119b443]`},
		{`community Ex4mple! RO`, `community [SEGREDO:community:1119b443] RO`},
		{`key-string 'Ex4mple!'`, `key-string '[SEGREDO:chave:1119b443]'`},
		{`ação 🦊 comment="senha: Ex4mple!"`, `ação 🦊 comment="senha: [SEGREDO:senha:1119b443]"`},
		{`source="/user set password=\"Ex4mple!\";"`, `source="/user set password=\"[SEGREDO:senha:1119b443]\";"`},
		{`https://Ex4mple!:Ex4mple!@example.org/?token=Ex4mple!&a=b`, `https://[SEGREDO:usuario:1119b443]:[SEGREDO:senha:1119b443]@example.org/?token=[SEGREDO:token:1119b443]&a=b`},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got := check(t, []string{tc.input}, nil)
			if got.Lines[0] != tc.want || len(got.Suspicions) > 0 {
				t.Errorf("got %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestContinued(t *testing.T) {
	s := `set password="Ex4mple!" disabled=no`
	for i := 1; i < len(s); i++ {
		got := check(t, []string{s[:i] + `\`, "    " + s[i:]}, nil)
		if len(got.Masks) == 0 || strings.Count(strings.Join(got.Lines, ""), "1119b443") != len(got.Masks) || len(got.Suspicions) > 0 {
			t.Errorf("split %d: %+v", i, got)
		}
	}
	got := check(t, []string{"/snmp community", "add name=Ex4mple!", "/ip address", "add name=public", "-----BEGIN PRIVATE KEY-----", "abc", "def", "-----END PRIVATE KEY-----"}, nil)
	if len(got.Masks) != 5 || got.Lines[4] != got.Lines[7] {
		t.Error(got)
	}
}
func TestHarmless(t *testing.T) {
	for _, s := range []string{"password-policy", "authentication-mode aaa", `set password=""`, "/snmp community", "/ppp secret", "community-list x", "community 65000:100", "public-key=ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopq="} {
		if got := check(t, []string{s}, nil); len(got.Masks)+len(got.Suspicions) != 0 {
			t.Error(got)
		}
	}
}
func TestSuspicious(t *testing.T) {
	got := check(t, []string{"ação password=ok senha?", "token", "0123456789abcdef0123456789abcdef", "data=ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopq="}, nil)
	if len(got.Suspicions) != 4 || got.Suspicions[0].Start != len([]rune(got.Lines[0]))-6 {
		t.Error(got)
	}
}
func check(t *testing.T, lines []string, rules []Rule) Result {
	t.Helper()
	e := New([]byte("test"))
	r := e.Apply(lines, rules)
	if len(r.Lines) != len(lines) {
		t.Fatal("line count changed")
	}
	if next := e.Apply(r.Lines, rules); !reflect.DeepEqual(r, next) {
		t.Fatalf("not idempotent: %q -> %q", r.Lines, next.Lines)
	}
	for _, span := range append(r.Masks, r.Suspicions...) {
		if span.Line < 1 || span.Line > len(lines) || span.Start < 0 || span.End <= span.Start || span.End > utf8.RuneCountInString(r.Lines[span.Line-1]) {
			t.Fatal("invalid span", span)
		}
		if span.Type != "" && !marker.MatchString(string([]rune(r.Lines[span.Line-1])[span.Start:span.End])) {
			t.Fatal("invalid marker")
		}
	}
	return r
}
func FuzzApply(f *testing.F) {
	for _, s := range []string{"a", "foobarpassword=abc", "password=foo", `password="abc`, "pass\\\n word=x", "-----BEGIN CERTIFICATE-----", "/snmp community\nadd name=x", "custom=xyz", "password 7 x", "https://a:p@example.org"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		const planted = "FuzzPlanted9a4"
		s = strings.ReplaceAll(s, planted, "x")
		command := "set password=" + planted
		cut := len(s) % len(command)
		lines := append([]string{command[:cut] + `\`, strings.Repeat(" ", 1+len(s)%10) + command[cut:]}, strings.Split(s, "\n")...)
		out := check(t, lines, []Rule{{Literal: "foobar", KeyPrefix: "custom="}})
		if len(out.Masks) == 0 || out.Masks[0].Line > 2 || strings.Contains(strings.Join(out.Lines, "\n"), planted) {
			t.Fatal("planted value escaped")
		}
	})
}

func TestScriptAndProtocolVariants(t *testing.T) {
	for _, s := range []string{
		`Authorization: Bearer Ex4mple!`,
		`source=":local pass \"Ex4mple!\"; :put \\$pass"`,
		`/tool fetch url="https://example.org/?api_key=Ex4mple!&v=1"`,
		`comment="senha antiga: Ex4mple!"`,
		`ldp md5 cipher Ex4mple!`,
		`ip ospf message-digest-key 20 md5 7 Ex4mple!`,
		`radius-server shared-key simple Ex4mple!`,
		`authentication-key Ex4mple!;`,
		`neighbor 192.0.2.1 password 0 Ex4mple!`,
		`ipsec pre-shared-key ascii Ex4mple!`,
		`admin_password=Ex4mple!`,
	} {
		r := check(t, []string{s}, nil)
		if len(r.Masks) != 1 || !strings.Contains(r.Lines[0], "1119b443") || strings.Contains(r.Lines[0], "Ex4mple!") {
			t.Errorf("unmasked value in %q", s)
		}
	}
	r := check(t, []string{`source=":local password \"abc\\\"Ex4mple!\";"`}, nil)
	if strings.Contains(r.Lines[0], "Ex4mple!") {
		t.Error("embedded quote ended payload")
	}
}
