package redact

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Placeholder is the replacement for a value selected by the user.
func (e *Engine) Placeholder(literal string) string { return e.mask("regra", literal) }

func (e *Engine) mask(kind, plaintext string) string {
	mac := hmac.New(sha256.New, e.key)
	mac.Write([]byte(plaintext))
	return "[SEGREDO:" + kind + ":" + hex.EncodeToString(mac.Sum(nil)[:4]) + "]"
}

type extra struct {
	literal string
	prefix  *regexp.Regexp
}

func (x extra) matches(s string) []interval {
	var literals, values []interval
	if x.literal != "" {
		for pos := 0; pos < len(s); {
			index := strings.Index(s[pos:], x.literal)
			if index < 0 {
				break
			}
			start := pos + index
			pos = start + len(x.literal)
			literals = append(literals, interval{start, pos, "regra"})
		}
	}
	if x.prefix != nil {
		cursor := 0
		for _, m := range x.prefix.FindAllStringIndex(s, -1) {
			if m[0] < cursor {
				continue
			}
			v := value(s, m[1], "regra")
			values = append(values, v)
			cursor = v.end
		}
	}
	return merge(literals, values)
}

// Apply works on logical commands, then projects each match back onto
// the physical lines. A continued value has one HMAC across all fragments.
func (e *Engine) Apply(lines []string, rules []Rule) Result {
	r := Result{Lines: append([]string{}, lines...), Masks: []Span{}, Suspicions: []Span{}}
	extras := make([]extra, len(rules))
	for i, rule := range rules {
		extras[i].literal = rule.Literal
		if rule.KeyPrefix != "" {
			extras[i].prefix, _ = regexp.Compile(`(?i)\b` + regexp.QuoteMeta(rule.KeyPrefix) + `\s*`)
		}
	}
	snmp := false
	for i := 0; i < len(lines); {
		if pemStart.MatchString(lines[i]) {
			end := i + 1
			for !pemEnd.MatchString(lines[end-1]) && end < len(lines) {
				end++
			}
			m := e.mask("certificado", strings.Join(lines[i:end], "\n"))
			for ; i < end; i++ {
				r.Lines[i] = m
			}
			continue
		}
		end := i + 1
		for end < len(lines) && strings.HasSuffix(lines[end-1], `\`) && !pemStart.MatchString(lines[end]) {
			end++
		}
		group := r.Lines[i:end]
		s, parts := join(group)
		if strings.HasPrefix(strings.TrimSpace(s), "/") {
			snmp = snmpMenu.MatchString(s)
		}
		scan := s
		if strings.Contains(s, "[SEGREDO:") {
			scan = marker.ReplaceAllStringFunc(s, func(m string) string { return strings.Repeat("!", len(m)) })
		}
		found := credentials(scan, snmp)
		var manual []interval
		for _, x := range extras {
			manual = merge(manual, x.matches(scan))
		}
		if len(manual) > 0 {
			// A literal can end exactly where a previously unrecognized
			// keyword begins. Account for the new word boundary immediately,
			// retaining every match found in the original document.
			projected := []byte(scan)
			for _, v := range manual {
				for j := v.start; j < v.end; j++ {
					projected[j] = '!'
				}
			}
			view := string(projected)
			found = merge(found, manual)
			found = merge(found, credentials(view, snmp))
			for _, x := range extras {
				found = merge(found, x.matches(view))
			}
		}
		if len(found) > 0 {
			e.replace(group, s, parts, found)
		}
		i = end
	}
	for i, s := range r.Lines {
		r.inspect(i+1, s)
	}
	return r
}

var commandVerb = regexp.MustCompile(`(?i)(?:^|\s)(?:set|add)$`)

type part struct{ offset, indent, length int }

func join(lines []string) (string, []part) {
	if len(lines) == 1 {
		return lines[0], []part{{0, 0, len(lines[0])}}
	}
	var b strings.Builder
	parts := make([]part, len(lines))
	for i, line := range lines {
		s := line
		if i > 0 {
			s = strings.TrimLeft(s, " \t")
			// A wrap after the command verb can carry its separator
			// onto the next line. Otherwise all indentation is formatting.
			previous := strings.TrimSuffix(lines[i-1], `\`)
			if n := len(line) - len(s); n > 0 && commandVerb.MatchString(previous) {
				s = line[n-1:]
			}
		}
		indent := len(line) - len(s)
		if i < len(lines)-1 {
			s = strings.TrimSuffix(s, `\`)
		}
		parts[i] = part{b.Len(), indent, len(s)}
		b.WriteString(s)
	}
	return b.String(), parts
}

// Keep existing placeholders opaque, including adjacent placeholders
// produced by a previous pass over a continued value.
func (e *Engine) replace(lines []string, s string, parts []part, found []interval) {
	var edits []interval
	cursor := 0
	for _, m := range marker.FindAllStringIndex(s, -1) {
		for len(found) > 0 && found[0].start < m[0] {
			v := found[0]
			if start := max(cursor, v.start); start < m[0] {
				edits = append(edits, interval{start, min(v.end, m[0]), v.kind})
			}
			if v.end > m[0] {
				break
			}
			found = found[1:]
		}
		cursor = m[1]
		for len(found) > 0 && found[0].end <= cursor {
			found = found[1:]
		}
	}
	for _, v := range found {
		v.start = max(cursor, v.start)
		if v.start < v.end {
			edits = append(edits, v)
		}
	}
	var replacement string
	for i, p := range parts {
		line := lines[i]
		last := 0
		var b strings.Builder
		for len(edits) > 0 && edits[0].start < p.offset+p.length {
			v := edits[0]
			if replacement == "" {
				replacement = e.mask(v.kind, s[v.start:v.end])
			}
			b.WriteString(line[last : p.indent+max(0, v.start-p.offset)])
			b.WriteString(replacement)
			last = p.indent + min(p.length, v.end-p.offset)
			if v.end > p.offset+p.length {
				break
			}
			edits = edits[1:]
			replacement = ""
		}
		if b.Len() > 0 {
			b.WriteString(line[last:])
			lines[i] = b.String()
		}
	}
}

// A WAN service with PPPoE always has the password of a customer. If nothing
// was masked, the syntax is one we do not know.
var wanLogin = regexp.MustCompile(`(?i)\bwan[-_]?cfg\s.*\b(pppoe(?:v6)?)\s`)

var safeTail = regexp.MustCompile(`(?i)^(?:(?:\\?["\x27])?\s*:\s*\\?["\x27]?\[SEGREDO:|(?:-auth|\s+(?:temp(?:orária)?|antiga|nova|provisória))?\s*[:=]?\s*["\x27]?\[SEGREDO:|-policy\b|-list\b|-last-change\s+\d+\s*$|\s*[:=]\s*(?:""|'')|\s*[:= ]?\s*(?:(?:read(?:[-_]?only|[-_]?write)?|write|simple|cipher|irreversible-cipher|encrypted|plain|md5|[0-9]+)\s+){0,4}[\\'"]*\[SEGREDO:|\s*[:= ]?\s*['"]?\\$)`)

func (r *Result) inspect(line int, s string) {
	// Convert offsets incrementally, so many matches on one line stay linear.
	last, runes := 0, 0
	span := func(a, b int) Span {
		runes += utf8.RuneCountInString(s[last:a])
		start := runes
		runes += utf8.RuneCountInString(s[a:b])
		last = b
		return Span{Line: line, Start: start, End: runes}
	}
	markers := marker.FindAllStringSubmatchIndex(s, -1)
	for _, m := range markers {
		v := span(m[0], m[1])
		v.Type = s[m[2]:m[3]]
		r.Masks = append(r.Masks, v)
	}
	last, runes = 0, 0
	for _, m := range suspicious.FindAllStringIndex(s, -1) {
		for len(markers) > 0 && markers[0][1] <= m[0] {
			markers = markers[1:]
		}
		if len(markers) > 0 && m[0] >= markers[0][0] {
			continue
		}
		tail := s[m[1]:]
		before := strings.ToLower(strings.TrimSpace(s[max(0, m[0]-32):m[0]]))
		word := strings.ToLower(s[m[0]:m[1]])
		if safeTail.MatchString(tail) || word == "pass" && strings.HasSuffix(before, "allow-") ||
			word == "password" && strings.HasSuffix(before, "authentication-type") ||
			word == "psk" && strings.HasSuffix(before, `proposal "`) || // the name of a default StoneOS proposal
			word == "psk" && (strings.HasSuffix(before, "wpa2-") || strings.HasSuffix(before, "wpa-")) && !strings.HasPrefix(tail, "=") ||
			(word == "community" && (strings.HasSuffix(before, "/snmp") || bgpCommunity.MatchString(strings.TrimLeft(tail, " \t=")))) ||
			(word == "secret" && strings.HasSuffix(before, "/ppp")) {
			continue
		}
		v := span(m[0], m[1])
		v.Cause = "Possível senha ou chave sem valor mascarado. Confira este trecho."
		r.Suspicions = append(r.Suspicions, v)
	}
	if m := wanLogin.FindStringSubmatchIndex(s); m != nil && !marker.MatchString(s) {
		last, runes = 0, 0
		v := span(m[2], m[3])
		v.Cause = "Serviço PPPoE sem senha mascarada. Confira este trecho."
		r.Suspicions = append(r.Suspicions, v)
	}
	last, runes = 0, 0
	for _, m := range blob.FindAllStringIndex(s, -1) {
		a, b := m[0], m[1]
		if k := strings.IndexByte(s[a:b], '='); k >= 0 && k < b-a-2 {
			a += k + 1
		}
		if publicKey.MatchString(s[max(0, a-60):a]) || stoneOSName.MatchString(s[a:b]) || !looksLikeKey(s[a:b]) {
			continue
		}
		v := span(a, b)
		v.Cause = "Sequência longa que parece uma chave. Confira antes de liberar."
		r.Suspicions = append(r.Suspicions, v)
	}
}

// Long names that every StoneOS configuration has. Without this, each new
// version of a Hillstone would wait for a person.
var stoneOSName = regexp.MustCompile(`^(?:trust_domain_ssl_proxy_(?:rsa|ecc)_\d{3,4}|icmp-unreachable-session-keep|hillstone-dashboard-query-group)$`)

func looksLikeKey(s string) bool {
	if len(s) < 28 {
		return false
	}
	var seen [256]bool
	distinct := 0
	isHex := true
	for i := range len(s) {
		c := s[i]
		if !seen[c] {
			distinct++
			seen[c] = true
		}
		if !strings.ContainsRune("0123456789abcdefABCDEF", rune(c)) {
			isHex = false
		}
	}
	return isHex && len(s) >= 32 || distinct >= 16 || len(s) >= 40 && strings.HasSuffix(s, "=")
}
