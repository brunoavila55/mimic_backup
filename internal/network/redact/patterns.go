package redact

import (
	"regexp"
	"strings"
)

var (
	marker   = regexp.MustCompile(`\[SEGREDO:(senha|psk|community|chave|hash|certificado|token|usuario|regra):[0-9a-f]{8}\]`)
	pemStart = regexp.MustCompile(`-----BEGIN [A-Z0-9 -]+-----`)
	pemEnd   = regexp.MustCompile(`-----END [A-Z0-9 -]+-----`)
	snmpMenu = regexp.MustCompile(`(?i)^\s*/snmp[ /]community(?:\s|$)`)
	snmpName = regexp.MustCompile(`(?i)\bname\s*=\s*`)
	// A keyword must end before a separator. In particular, password-policy,
	// community-list and authentication-mode are not credentials.
	keyword = regexp.MustCompile(`(?i)\b(` +
		`(?:(?:encrypted|plain-text|user|admin|login|enable|ftp|pppoe|auth|priv|authentication|privacy)[-_])?password(?:-hash|-auth)?|passwd|pwd|pass|senha(?:\s+(?:temp(?:orária)?|antiga|nova|provisória))?|passphrase|pass-phrase|` +
		`(?:radius-server |radius-|shared-|client[-_]|api[-_]|ipsec-)?secret|(?:wpa2?-|wifi-|ipsec-)?pre-?shared-key|(?:wpa2?[-_])?psk|security-key|securityname|(?:local|global|set) cert(?:ificate)?|` +
		`(?:private|shared|auth|authentication|privacy|encryption|md5|tcp-md5|tcp|static|wep|radius|ospf|bgp|ldp)[-_]?key[0-9]?|key-string|key|community|community-string|` +
		`(?:access[-_]?|auth[-_]?|api[-_]?|bot[-_]?|refresh[-_]?)?token|api[-_.]?key|authorization|bearer|chave|segredo|contraseña|` +
		`(?:authentication-mode|authentication|auth)\s+(?:md5|hmac-sha256|simple)|irreversible-cipher|cipher|md5-password|tcp-md5|(?:ldp|ospf|bgp) md5` +
		`)((?:\\?["'])?\s*[:=]\s*|\s+)`)
	qualifier = regexp.MustCompile(`(?i)^(?:read(?:[-_]?only|[-_]?write)?|write|ro|rw|simple|irreversible-cipher|cipher|encrypted|clear|plaintext|plain-text|ascii|hex|md5|sha[0-9]*|aes128|bearer|basic|plain|key-string|0|5|6|7|8|9)\s+`)
	keyID     = regexp.MustCompile(`^\d+\s+`)
	// "crypto isakmp key 123456 address 192.0.2.1": the number is the key itself.
	notKeyID     = regexp.MustCompile(`(?i)^\d+\s+(?:address|hostname)\b`)
	bgpCommunity = regexp.MustCompile(`^\d+:\d+(?::\d+)?(?:$|[,; \t])`)
	urlLogin     = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://([^\s/@:"']+):([^\s/"']+)@`)
	botToken     = regexp.MustCompile(`(?i)/bot([0-9]+:[a-z0-9_-]+)`)
	suspicious   = regexp.MustCompile(`(?i)\b(?:[a-z0-9]+[_.])*(?:pw|pass(?:word|wd|phrase)?|pwd|senha[s]?|segredo[s]?|chave[s]?|secret[s]?|token[s]?|credencia(?:l|is)|credential[s]?|psk|pswd|wpa[-_]?key|api[-_]?key|private[-_]?key|community|contraseña)\b`)
	blob         = regexp.MustCompile(`[a-zA-Z0-9+/_=-]{28,}`)
	publicKey    = regexp.MustCompile(`(?i)\bpublic[-_]?key\s*[:= ]\s*["']?$`)
)

type interval struct {
	start, end int
	kind       string
}

func kindOf(key string) string {
	switch {
	case strings.HasSuffix(key, " cert"), strings.HasSuffix(key, " certificate"):
		return "certificado"
	case strings.Contains(key, "community"), key == "securityname":
		return "community"
	case strings.Contains(key, "token"), strings.HasPrefix(key, "api"), key == "authorization", key == "bearer":
		return "token"
	case strings.Contains(key, "shared-key"), strings.Contains(key, "psk"), key == "ipsec-secret":
		return "psk"
	case strings.Contains(key, "cipher"), strings.Contains(key, "hash"):
		return "hash"
	case strings.Contains(key, "key"), key == "chave", strings.Contains(key, "md5"):
		return "chave"
	}
	return "senha"
}

// A quote or semicolon ends an unquoted value only when nothing else is glued to it.
// Anywhere else it is part of the password, and stopping there would show the rest.
var closing = regexp.MustCompile(`^(?:\\*["';])[\\"';)}\],]*(?:\s|$)`)

// value locates the payload, excluding surrounding quotes, including the
// escaped delimiters used for strings embedded in a RouterOS script.
func value(s string, start int, kind string) interval {
	tail := s[start:]
	for _, q := range []string{`\\"`, `\"`, `\'`, `"`, `'`} {
		if !strings.HasPrefix(tail, q) {
			continue
		}
		start += len(q)
		for i := start; i < len(s); i++ {
			if strings.HasPrefix(s[i:], q) {
				return interval{start, i, kind}
			}
			if s[i] == '\\' {
				// In an embedded quoted value, three backslashes and a
				// quote represent a literal quote, not the closing delimiter.
				if len(q) == 2 && strings.HasPrefix(s[i:], `\\`+q) {
					i += 3
					continue
				}
				i++
			}
		}
		return interval{start, len(s), kind}
	}
	i := start
	for i < len(s) {
		if strings.IndexByte(" \t\n\r", s[i]) >= 0 || closing.MatchString(s[i:]) {
			break
		}
		if s[i] == '&' && strings.Contains(s[max(0, start-128):start], "?") {
			break
		}
		if s[i] == '\\' && i+1 < len(s) && strings.IndexByte(" \t\n\r", s[i+1]) < 0 {
			i++
		}
		i++
	}
	return interval{start, i, kind}
}

func credentials(s string, snmp bool) []interval {
	var out []interval
	cursor := 0
	for _, m := range keyword.FindAllStringSubmatchIndex(s, -1) {
		if m[0] < cursor {
			continue
		}
		if m[0] >= 7 && strings.EqualFold(s[m[0]-7:m[0]], "public-") {
			continue
		}

		key := strings.ToLower(s[m[2]:m[3]])
		i := m[1]
		assignment := strings.ContainsAny(s[m[4]:i], "=:")
		if !assignment || key == "authorization" {
			if key == "pass" && m[0] >= 6 && strings.EqualFold(s[m[0]-6:m[0]], "allow-") {
				continue
			}
			before := strings.ToLower(strings.TrimSpace(s[max(0, m[0]-32):m[0]]))
			if (key == "psk" || strings.HasSuffix(key, "-psk")) && strings.HasSuffix(before, "=") {
				continue
			}
			if (key == "secret" && strings.HasSuffix(before, "/ppp")) || (key == "community" && strings.HasSuffix(before, "/snmp")) ||
				(key == "key" && strings.HasSuffix(before, "public")) {
				continue
			}
			if strings.Contains(key, "md5") || strings.Contains(key, "sha256") || strings.HasSuffix(key, "key") && !notKeyID.MatchString(s[i:]) {
				if id := keyID.FindString(s[i:]); id != "" && i+len(id) < len(s) {
					i += len(id)
				}
			}
			// Encoding tags only modify whitespace-delimited values.
			for j := 0; j < 4; j++ {
				q := qualifier.FindString(s[i:])
				if q == "" || i+len(q) == len(s) {
					break
				}
				i += len(q)
			}
		}
		if key == "community" && bgpCommunity.MatchString(s[i:]) {
			continue
		}
		v := value(s, i, kindOf(key))
		if v.start < v.end {
			out = append(out, v)
			cursor = v.end
		}
	}
	if snmp {
		var names []interval
		cursor = 0
		for _, m := range snmpName.FindAllStringIndex(s, -1) {
			if m[0] < cursor || m[0] > 0 && s[m[0]-1] == '-' {
				continue
			}
			v := value(s, m[1], "community")
			names = append(names, v)
			cursor = v.end
		}
		out = merge(out, names)
	}
	var urls []interval
	for _, m := range urlLogin.FindAllStringSubmatchIndex(s, -1) {
		urls = append(urls, interval{m[2], m[3], "usuario"}, interval{m[4], m[5], "senha"})
	}
	var bots []interval
	for _, m := range botToken.FindAllStringSubmatchIndex(s, -1) {
		bots = append(bots, interval{m[2], m[3], "token"})
	}
	return merge(merge(out, otherFormats(s)), merge(urls, bots))
}

// merge unions two ordered sets. An overlapping user rule must never
// shorten an existing credential match.
func merge(a, b []interval) []interval {
	if len(b) == 0 {
		return a
	}
	result := make([]interval, 0, len(a)+len(b))
	for len(a)+len(b) > 0 {
		if len(a) == 0 || len(b) > 0 && b[0].start < a[0].start {
			a, b = b, a
		}
		v := a[0]
		a = a[1:]
		if v.end <= v.start {
			continue
		}
		if n := len(result); n > 0 && v.start < result[n-1].end {
			result[n-1].end = max(result[n-1].end, v.end)
		} else {
			result = append(result, v)
		}
	}
	return result
}
