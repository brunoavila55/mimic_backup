package vendors

import (
	"regexp"
	"strings"
	"unicode"
)

var ansiCSIRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func stripANSI(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	return ansiCSIRe.ReplaceAllString(s, "")
}

func hasAlphaNum(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// isStandalonePrompt checks whether a column-0 line is a network CLI prompt
// such as "SW-CORE-01#", "SW>", "<LAB-huawei>", or "[LAB-huawei]".
func isStandalonePrompt(trimmed string) bool {
	if len(trimmed) < 2 || len(trimmed) > 80 {
		return false
	}
	if strings.ContainsAny(trimmed, " \t") {
		return false
	}
	last := trimmed[len(trimmed)-1]
	switch last {
	case '#', '>', '$', '%':
		return hasAlphaNum(trimmed[:len(trimmed)-1])
	case ']':
		return strings.HasPrefix(trimmed, "[") && hasAlphaNum(trimmed[1:len(trimmed)-1])
	default:
		return false
	}
}

type lineSpan struct {
	start      int
	contentEnd int
	nextStart  int
	text       string
}

func splitLineSpans(s string) []lineSpan {
	if s == "" {
		return nil
	}
	var lines []lineSpan
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			contentEnd := i
			if contentEnd > start && s[contentEnd-1] == '\r' {
				contentEnd--
			}
			lines = append(lines, lineSpan{
				start:      start,
				contentEnd: contentEnd,
				nextStart:  i + 1,
				text:       s[start:contentEnd],
			})
			start = i + 1
		}
	}
	if start < len(s) {
		contentEnd := len(s)
		if contentEnd > start && s[contentEnd-1] == '\r' {
			contentEnd--
		}
		lines = append(lines, lineSpan{
			start:      start,
			contentEnd: contentEnd,
			nextStart:  len(s),
			text:       s[start:contentEnd],
		})
	}
	return lines
}

func inOpenBannerSpans(lines []lineSpan) bool {
	var delim string
	for _, ln := range lines {
		line := stripANSI(ln.text)
		if delim != "" {
			if bannerContainsDelim(line, delim) {
				delim = ""
			}
			continue
		}
		if nextDelim, rest, ok := parseBannerDelim(line); ok {
			if !bannerContainsDelim(rest, nextDelim) {
				delim = nextDelim
			}
		}
	}
	return delim != ""
}

func bannerContainsDelim(line, delim string) bool {
	if strings.Contains(line, delim) {
		return true
	}
	if delim == "^C" && strings.ContainsRune(line, '\x03') {
		return true
	}
	return false
}

func parseBannerDelim(line string) (delim string, rest string, ok bool) {
	trimmed := strings.TrimLeft(line, " \t")
	lower := strings.ToLower(trimmed)

	// Cisco: "banner <type> <delim>[text]"
	if strings.HasPrefix(lower, "banner ") {
		afterBanner := strings.TrimLeft(trimmed[len("banner "):], " \t")
		sp := strings.IndexAny(afterBanner, " \t")
		if sp <= 0 {
			return "", "", false
		}
		afterType := strings.TrimLeft(afterBanner[sp+1:], " \t")
		if afterType == "" {
			return "", "", false
		}
		if strings.HasPrefix(afterType, "^C") {
			return "^C", afterType[2:], true
		}
		r := []rune(afterType)[0]
		d := string(r)
		return d, afterType[len(d):], true
	}

	// Huawei: "header <login|shell> information <delim>[text]"
	if strings.HasPrefix(lower, "header ") {
		const marker = " information "
		idx := strings.Index(lower, marker)
		if idx <= 0 {
			return "", "", false
		}
		afterInfo := strings.TrimLeft(trimmed[idx+len(marker):], " \t")
		if afterInfo == "" {
			return "", "", false
		}
		r := []rune(afterInfo)[0]
		d := string(r)
		return d, afterInfo[len(d):], true
	}

	return "", "", false
}

// matchCommandEcho checks if trimmed is either exact cmd or "<prompt>[ ]<cmd>".
func matchCommandEcho(trimmed, cmd string) (prompt string, ok bool) {
	if cmd == "" {
		return "", false
	}
	if trimmed == cmd {
		return "", true
	}
	if !strings.HasSuffix(trimmed, cmd) {
		return "", false
	}
	prefix := strings.TrimSpace(trimmed[:len(trimmed)-len(cmd)])
	if isStandalonePrompt(prefix) {
		return prefix, true
	}
	return "", false
}

func matchAnyCommandEcho(trimmed string, cmds []string) (prompt string, ok bool) {
	for _, cmd := range cmds {
		if p, matched := matchCommandEcho(trimmed, cmd); matched {
			return p, true
		}
	}
	return "", false
}

// stripInteractiveFraming removes interactive login text, prep commands, echoed
// main command, and trailing CLI prompt from an interactive capture. It is
// idempotent and conservative: if a boundary cannot be established safely
// before configuration lines begin, it keeps the content untouched.
func stripInteractiveFraming(
	raw string,
	prepCommands []string,
	mainCommand string,
	isConfigStart func(trimmed string) bool,
	isConfigStatement func(trimmed string) bool,
) string {
	lines := splitLineSpans(raw)
	if len(lines) == 0 {
		return ""
	}

	// 1. Identify trailing standalone prompt outside any open banner.
	lastNonEmpty := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(stripANSI(lines[i].text)) != "" {
			lastNonEmpty = i
			break
		}
	}
	if lastNonEmpty < 0 {
		return ""
	}

	endLine := lastNonEmpty + 1
	trailingPrompt := ""
	lastClean := stripANSI(lines[lastNonEmpty].text)
	lastTrimmed := strings.TrimSpace(lastClean)
	if lastClean == strings.TrimLeft(lastClean, " \t") &&
		isStandalonePrompt(lastTrimmed) &&
		!inOpenBannerSpans(lines[:lastNonEmpty]) {
		trailingPrompt = lastTrimmed
		endLine = lastNonEmpty
	}
	if endLine == 0 {
		return ""
	}

	// 2. Scan the preamble before configuration content starts.
	cutAfter := -1
	inlinePrefix := ""
	sawPrep := false
	preamblePrompt := ""

	for i := 0; i < endLine; i++ {
		clean := stripANSI(lines[i].text)
		trimmed := strings.TrimSpace(clean)
		if trimmed == "" {
			continue
		}

		// Main command echo is the strongest boundary: everything up through it
		// belongs to the login/prep preamble.
		if _, ok := matchCommandEcho(trimmed, mainCommand); ok {
			cutAfter = i
			inlinePrefix = ""
			break
		}

		// Prep command echo (e.g. "terminal length 0", "screen-length 0 temporary").
		if p, ok := matchAnyCommandEcho(trimmed, prepCommands); ok {
			sawPrep = true
			if p != "" {
				preamblePrompt = p
			}
			cutAfter = i
			continue
		}

		// Standalone prompt line in the preamble.
		if clean == strings.TrimLeft(clean, " \t") && isStandalonePrompt(trimmed) {
			if sawPrep || (trailingPrompt != "" && trimmed == trailingPrompt) {
				preamblePrompt = trimmed
				cutAfter = i
				continue
			}
			// If this prompt is directly followed by a prep/main command or strong
			// config start on a later line, record it conservatively.
			if preamblePrompt == "" {
				preamblePrompt = trimmed
			}
			if nextNonEmpty := nextNonEmptyTrimmed(lines, i+1, endLine); nextNonEmpty != "" && isConfigStart(nextNonEmpty) {
				cutAfter = i
			}
			continue
		}

		// ECHO=0 case: prompt glued directly onto prep output or first config line
		// (e.g. "R1#Building configuration..." or "<SW>Info: ...").
		if matchedPrefix, rest, ok := stripKnownPromptPrefix(clean, preamblePrompt, trailingPrompt); ok {
			restTrimmed := strings.TrimSpace(rest)
			if restTrimmed == mainCommand {
				cutAfter = i
				inlinePrefix = ""
				break
			}
			if _, isPrep := matchAnyCommandEcho(restTrimmed, prepCommands); isPrep {
				sawPrep = true
				cutAfter = i
				continue
			}
			if strings.HasPrefix(restTrimmed, "Info:") {
				sawPrep = true
				cutAfter = i
				continue
			}
			if isConfigStart(restTrimmed) || isConfigStatement(restTrimmed) {
				cutAfter = i - 1
				inlinePrefix = matchedPrefix
				break
			}
		}

		// Huawei prep info line right after a prep command.
		if sawPrep && strings.HasPrefix(trimmed, "Info:") {
			cutAfter = i
			continue
		}

		// Once actual configuration content begins, stop scanning so banners or
		// descriptions containing the command name or prompt never trigger a cut.
		if isConfigStart(trimmed) || isConfigStatement(trimmed) {
			break
		}
		if sawPrep && trimmed == "#" {
			break
		}
	}

	startByte := lines[0].start
	if cutAfter+1 >= endLine {
		return ""
	}
	if cutAfter >= 0 {
		startByte = lines[cutAfter+1].start
	}
	endByte := lines[endLine-1].contentEnd
	if startByte >= endByte {
		return ""
	}

	out := raw[startByte:endByte]
	if inlinePrefix != "" && strings.HasPrefix(out, inlinePrefix) {
		out = out[len(inlinePrefix):]
	}
	return out
}

func nextNonEmptyTrimmed(lines []lineSpan, from, end int) string {
	for i := from; i < end; i++ {
		if t := strings.TrimSpace(stripANSI(lines[i].text)); t != "" {
			return t
		}
	}
	return ""
}

func stripKnownPromptPrefix(clean, preamblePrompt, trailingPrompt string) (prefix, rest string, ok bool) {
	for _, p := range []string{preamblePrompt, trailingPrompt} {
		if p == "" {
			continue
		}
		if strings.HasPrefix(clean, p) {
			return p, clean[len(p):], true
		}
	}
	return "", "", false
}

func isCaretLine(trimmed string) bool {
	return trimmed == "^"
}

// allLinesAreErrors returns true only when normalized has at least one line
// matching isErrorLine and every other non-blank line is either an error line
// or a CLI caret pointer ("^"). Any configuration line causes it to return false.
func allLinesAreErrors(normalized string, isErrorLine func(trimmed string) bool) bool {
	hasError := false
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(strings.TrimRight(stripANSI(line), "\r"))
		if trimmed == "" {
			continue
		}
		if isErrorLine(trimmed) {
			hasError = true
			continue
		}
		if isCaretLine(trimmed) {
			continue
		}
		return false
	}
	return hasError
}
