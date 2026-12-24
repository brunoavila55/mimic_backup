package redact

import (
	"regexp"
	"slices"
	"strings"
)

const secretWord = `password|passwd|passphrase|pwd|secret|psk|token|community|senha|segredo`

// format locates a credential the generic keyword pattern cannot see. The
// value starts at the last capture group, or after the match without groups.
type format struct {
	pattern *regexp.Regexp
	kind    string
}

var formats = []format{
	// admin_pass=, adminPassword:, snmp.rocommunity=, radius_secret=
	{regexp.MustCompile(`(?i)\b[a-z0-9_.-]*(?:` + secretWord + `)\\?["']?\s*[:=]\s*`), "senha"},
	{regexp.MustCompile(`\b[A-Za-z0-9_.-]*(?:[_.-][Pp]ass|[a-z0-9]Pass|_PASS|[_.-]?\b(?i:pw|pswd|snh))\\?["']?\s*[:=]\s*`), "senha"},
	// Script variables: :global pw "value"
	{regexp.MustCompile(`(?i):(?:global|local|set)\s+[a-z0-9_-]*(?:pw|pass|key|` + secretWord + `)[a-z0-9_-]*\s+`), "senha"},
	{regexp.MustCompile(`(?i)<[^<>/]*(?:` + secretWord + `)[^<>]*>([^<]+)`), "senha"},

	// Huawei VRP
	{regexp.MustCompile(`(?i)\bmd5-password\s+(?:(?:cipher|plain)\s+)?\d+\.\d+\.\d+\.\d+\s+()\S`), "chave"},
	{regexp.MustCompile(`(?i)\bauthentication-mode\s+(?:md5|sha[0-9-]*|hmac-\S+)\s+(?:\d+\s+)?(?:(?:cipher|simple|plain)\s+)?()\S`), "chave"},
	{regexp.MustCompile(`(?i)\bprivacy-mode\s+\S+\s+(?:(?:cipher|simple)\s+)?()\S`), "chave"},
	// Huawei OLT
	{regexp.MustCompile(`(?i)\b(?:loid|checkcode|password)-auth\s+()\S`), "senha"},
	{regexp.MustCompile(`(?i)\bcheckcode\s+()\S`), "senha"},
	{regexp.MustCompile(`(?i)\bpppoe\s+username\s+\S+\s+(?:password\s+)?(?:cipher\s+)?()\S`), "senha"},
	{regexp.MustCompile(`(?i)\bterminal user name\s+\S+\s+()\S`), "senha"},

	// FiberHome OLT. The password of the customer comes after the user, without a keyword.
	{regexp.MustCompile(`(?i)\bpppoe(?:v6)?\s+pro\w*\s+(?:en|dis)\w*\s+\S+\s+()\S`), "senha"},
	{regexp.MustCompile(`(?i)\b(?:[\w-]*pswd|wpa[-_]?key)\s+()\S`), "senha"},
	{regexp.MustCompile(`(?i)\bwep[-_]key\s+\S+\s+()\S`), "senha"},
	{regexp.MustCompile(`(?i)\bwep[-_]key\s+\S+\s+\S+\s+()\S`), "senha"},
	{regexp.MustCompile(`(?i)\bwep[-_]key\s+\S+\s+\S+\s+\S+\s+()\S`), "senha"},
	{regexp.MustCompile(`(?i)\b(?:up|down)?load\s.*\bs?ftp\s+(?:config\s+)?\d+\.\d+\.\d+\.\d+\s+\S+\s+()\S`), "senha"},

	// Other brands
	{regexp.MustCompile(`(?i)\bsnmp-server host\s+\S+\s+(?:(?:traps|informs)\s+)?(?:version\s+(?:1|2c|3\s+\S+)\s+)?(?:community\s+)?()\S`), "community"},
	{regexp.MustCompile(`(?i)\bsnmp-server user\s.*?\sauth\s+(?:md5|sha(?:[ -]?(?:1|2|224|256|384|512))?(?:-(?:224|256|384|512))?)\s+()\S`), "chave"},
	{regexp.MustCompile(`(?i)\bsnmp-server user\s.*?\spriv\s+(?:(?:des|3des|aes)(?:[ -]?\d{3})?\s+)?()\S`), "chave"},
	{regexp.MustCompile(`(?i)\b(?:standby(?:\s+\d+)?|vrrp\s+\d+)\s+authentication\s+(?:text\s+|md5\s+key-(?:string|chain)\s+(?:[07]\s+)?)?()\S`), "chave"},
	// Hillstone StoneOS. The value of an administrator holds the state of the web interface.
	{regexp.MustCompile(`(?i)\bpre-share\s+()\S`), "psk"},
	{regexp.MustCompile(`(?i)\b(?:auth|enc)-protocol\s+(?:md5|sha\S*|3?des|aes\S*)\s+()\S`), "chave"},
	{regexp.MustCompile(`(?i)^\s*value\s+()"`), "token"},
	{regexp.MustCompile(`(?i)\br[ow]community6?\s+()\S`), "community"},
	{regexp.MustCompile(`\bENC\s+()\S`), "hash"},
}

var (
	// Free text typed by people. A value there has no reliable delimiter.
	freeText = regexp.MustCompile(`(?i)\b(?:comment|description|descricao|remark)(?:\s*[=:]\s*|\s+)(?:\\?"((?:[^"\\]|\\[^"])*)|([^"\s].*))`)
	noted    = regexp.MustCompile(`(?i)(?:^|[^\pL\d])(?:pw|pass|key|chave|credencia(?:l|is)|` + secretWord + `)(?:\s+(?:temp(?:orária)?|antiga|nova|provis[oó]ria))?[\s:=>-]+`)
	loginSep = regexp.MustCompile(`(?i)(?:^|[^\pL\d])(?:login|user|usu[aá]rio|acesso)[\s:=]+[^\s/|]+\s*[/|]\s*`)
	unquoted = regexp.MustCompile(`(?i)\s+[a-z][a-z0-9-]*=`)
)

func otherFormats(s string) []interval {
	var out []interval
	for _, f := range formats {
		var found []interval
		cursor := 0
		for _, m := range f.pattern.FindAllStringSubmatchIndex(s, -1) {
			start := m[1]
			if len(m) > 2 {
				start = m[len(m)-2]
			}
			if start < cursor || bgpCommunity.MatchString(s[start:]) {
				continue
			}
			v := value(s, start, f.kind)
			if strings.HasPrefix(s[m[0]:m[1]], "<") {
				v = interval{m[2], m[3], f.kind}
			}
			if v.end <= v.start {
				continue
			}
			found = append(found, v)
			cursor = v.end
		}
		out = merge(out, found)
	}
	return merge(out, notes(s))
}

// notes masks everything a person wrote after a word such as "senha". Hiding
// too much of a comment is acceptable, leaking part of a password is not.
func notes(s string) []interval {
	var out []interval
	for _, m := range freeText.FindAllStringSubmatchIndex(s, -1) {
		start, end := m[2], m[3]
		if start < 0 {
			start, end = m[4], m[5]
			// An unquoted RouterOS comment ends at the next property.
			if strings.Contains(s[m[0]:start], "=") {
				if next := unquoted.FindStringIndex(s[start:end]); next != nil {
					end = start + next[0]
				}
			}
		}
		text := s[start:end]
		var hits []int
		for _, re := range []*regexp.Regexp{noted, loginSep} {
			if k := re.FindStringIndex(text); k != nil {
				hits = append(hits, k[1])
			}
		}
		if len(hits) == 0 {
			continue
		}
		from := start + slices.Min(hits)
		if to := start + len(strings.TrimRight(text, " \t\r")); from < to {
			out = append(out, interval{from, to, "senha"})
		}
	}
	return out
}
