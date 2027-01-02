package diff

import "strings"

// Sections names where a configuration changed, such as "/ip firewall filter" or "interface ether1",
// in the order of the file. Only the name of the section is used, never the value of a changed line,
// because the result is stored and shown without hiding passwords.
func Sections(rows []InlineRow) []string {
	var names []string
	seen := map[string]bool{}
	// Each side has its own section: a removed line belongs to the old file.
	var old, current string
	for _, row := range rows {
		name, header := section(row.Line)
		if row.Sign != "+" && header {
			old = name
		}
		if row.Sign != "-" && header {
			current = name
		}
		if row.Sign == " " {
			continue
		}
		where := current
		if row.Sign == "-" {
			where = old
		}
		if where != "" && !seen[where] {
			seen[where] = true
			names = append(names, where)
		}
	}
	return names
}

// section reads the header of a part of the file. RouterOS starts it with a slash. The other brands
// write it without indentation and indent what is inside.
func section(line string) (string, bool) {
	if line == "" || strings.ContainsRune(" \t#!}", rune(line[0])) {
		return "", false
	}
	words := strings.Fields(line)
	if line[0] == '/' {
		for i, w := range words {
			if strings.ContainsAny(w, "=[\"") || routerOSVerbs[w] {
				words = words[:i]
				break
			}
		}
		return strings.Join(words, " "), len(words) > 0
	}
	if routerOSVerbs[words[0]] {
		return "", false // a line inside a RouterOS section
	}
	if len(words) > 1 && namedSections[words[0]] {
		return words[0] + " " + words[1], true
	}
	return words[0], true
}

var routerOSVerbs = map[string]bool{"add": true, "set": true, "remove": true, "disable": true, "enable": true, "print": true}

// namedSections are followed by a name that is never a secret.
var namedSections = map[string]bool{"interface": true, "vlan": true, "bgp": true, "ospf": true, "acl": true, "router": true, "ip": true, "traffic": true, "route-policy": true, "user-interface": true, "line": true}
