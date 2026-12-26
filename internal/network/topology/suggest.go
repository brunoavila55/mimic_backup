package topology

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/audit"
	"mimic/internal/network/store"
)

type linkCandidate struct {
	deviceA    int64
	interfaceA string
	deviceB    int64
	interfaceB string
	reason     string
}

type ipRecord struct {
	deviceID int64
	addr     netip.Addr
	prefix   netip.Prefix
	iface    string
}

type bgpRecord struct {
	deviceID int64
	remote   netip.Addr
}

type ifaceRecord struct {
	deviceID int64
	name     string
	desc     string
}

type pairKey struct {
	a, b int64
}

type exactLinkKey struct {
	a, b     int64
	ifA, ifB string
}

// Suggest inspects the inventory of each device's current released backup and creates
// suggested links from point-to-point subnets, BGP peers on shared subnets, and interface descriptions.
// ports are read straight from the released configurations, for what no AI has put in the inventory yet.
func (s *Service) Suggest(ctx context.Context, act audit.Actor, ports []Port) (int, error) {
	var created int
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		devices, err := q.ListDevicesForSuggest(ctx)
		if err != nil {
			return fmt.Errorf("list devices for suggest: %w", err)
		}
		invRows, err := q.ListCurrentReleasedInventoryForSuggest(ctx)
		if err != nil {
			return fmt.Errorf("list inventory for suggest: %w", err)
		}
		var ips []ipRecord
		var bgps []bgpRecord
		var ifaces []ifaceRecord

		for _, row := range invRows {
			if row.DeviceID == nil {
				continue
			}
			devID := *row.DeviceID
			attrs := decodeAttrs(row.Attributes)
			switch row.Kind {
			case "ip":
				raw := attrString(attrs, "endereco")
				if raw == "" {
					continue
				}
				pfx, err := netip.ParsePrefix(raw)
				if err != nil {
					continue
				}
				addr := pfx.Addr().Unmap()
				masked := netip.PrefixFrom(addr, pfx.Bits()).Masked()
				ips = append(ips, ipRecord{
					deviceID: devID,
					addr:     addr,
					prefix:   masked,
					iface:    attrString(attrs, "interface"),
				})
			case "peer_bgp":
				raw := attrString(attrs, "endereco_remoto")
				addr, ok := parseAddrFlexible(raw)
				if !ok {
					continue
				}
				bgps = append(bgps, bgpRecord{deviceID: devID, remote: addr})
			case "interface":
				desc := strings.TrimSpace(strings.Join([]string{
					attrString(attrs, "descricao"),
					attrString(attrs, "comentario"),
				}, " "))
				if desc == "" {
					continue
				}
				name := strings.TrimSpace(row.Name)
				if name == "" {
					name = attrString(attrs, "interface")
				}
				ifaces = append(ifaces, ifaceRecord{deviceID: devID, name: name, desc: desc})
			}
		}

		ips, ifaces = addPorts(ips, ifaces, ports)

		var candidates []linkCandidate
		candidates = append(candidates, suggestFromP2PSubnets(ips)...)
		candidates = append(candidates, suggestFromBGPPeers(ips, bgps)...)
		candidates = append(candidates, suggestFromDescriptions(devices, ifaces)...)

		created, err = insertCandidates(ctx, q, candidates)
		if err != nil {
			return err
		}
		return audit.Log(ctx, q, act, "sugestoes_geradas", "", map[string]any{"criadas": created})
	})
	return created, err
}

// Port is an interface as written in a released configuration.
type Port struct {
	DeviceID      int64
	Name, Comment string
	Addresses     []netip.Prefix
}

func addPorts(ips []ipRecord, ifaces []ifaceRecord, ports []Port) ([]ipRecord, []ifaceRecord) {
	type ipKey struct {
		device int64
		addr   netip.Addr
	}
	type ifaceKey struct {
		device int64
		name   string
	}
	seenIP, seenIface := map[ipKey]bool{}, map[ifaceKey]bool{}
	for _, r := range ips {
		seenIP[ipKey{r.deviceID, r.addr}] = true
	}
	for _, r := range ifaces {
		seenIface[ifaceKey{r.deviceID, r.name}] = true
	}
	for _, p := range ports {
		for _, a := range p.Addresses {
			if addr := a.Addr().Unmap(); !seenIP[ipKey{p.DeviceID, addr}] {
				ips = append(ips, ipRecord{deviceID: p.DeviceID, addr: addr, prefix: netip.PrefixFrom(addr, a.Bits()).Masked(), iface: p.Name})
			}
		}
		if p.Comment != "" && !seenIface[ifaceKey{p.DeviceID, p.Name}] {
			ifaces = append(ifaces, ifaceRecord{deviceID: p.DeviceID, name: p.Name, desc: p.Comment})
		}
	}
	return ips, ifaces
}

// PortLink is a link read from the comment of a port, such as by the LLM.
type PortLink struct {
	DeviceID int64
	Port     string
	TargetID int64
	Reason   string
}

// SuggestPorts records links as suggestions. When each side has a single port pointing to the
// other, both become one link.
func (s *Service) SuggestPorts(ctx context.Context, act audit.Actor, links []PortLink) (int, error) {
	byDir := map[[2]int64][]PortLink{}
	for _, l := range links {
		k := [2]int64{l.DeviceID, l.TargetID}
		byDir[k] = append(byDir[k], l)
	}
	var candidates []linkCandidate
	for _, l := range links {
		c := linkCandidate{deviceA: l.DeviceID, interfaceA: l.Port, deviceB: l.TargetID, reason: l.Reason}
		back := byDir[[2]int64{l.TargetID, l.DeviceID}]
		if len(back) == 1 && len(byDir[[2]int64{l.DeviceID, l.TargetID}]) == 1 {
			if l.DeviceID > l.TargetID {
				continue // the other side brings both ports
			}
			c.interfaceB = back[0].Port
		}
		candidates = append(candidates, c)
	}
	var created int
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if created, err = insertCandidates(ctx, q, candidates); err != nil {
			return err
		}
		return audit.Log(ctx, q, act, "sugestoes_geradas", "", map[string]any{"criadas": created, "llm": true})
	})
	return created, err
}

func insertCandidates(ctx context.Context, q *store.Queries, candidates []linkCandidate) (int, error) {
	created := 0
	existingLinks, err := q.ListAllLinksRaw(ctx)
	if err != nil {
		return 0, fmt.Errorf("list existing links: %w", err)
	}
	// Index existing links to prevent duplicates, resurrecting rejected links,
	// or suggesting when a confirmed interface-less link already exists for the pair.
	exactSeen := make(map[exactLinkKey]struct{}, len(existingLinks))
	confirmedWithoutIface := make(map[pairKey]struct{})
	pairIfA := make(map[pairKey]map[string]struct{})
	pairIfB := make(map[pairKey]map[string]struct{})

	recordLink := func(a, b int64, ifA, ifB, status string) {
		exactSeen[exactLinkKey{a, b, ifA, ifB}] = struct{}{}
		pk := pairKey{a, b}
		if status == "confirmada" && ifA == "" && ifB == "" {
			confirmedWithoutIface[pk] = struct{}{}
		}
		if ifA != "" {
			if pairIfA[pk] == nil {
				pairIfA[pk] = map[string]struct{}{}
			}
			pairIfA[pk][ifA] = struct{}{}
		}
		if ifB != "" {
			if pairIfB[pk] == nil {
				pairIfB[pk] = map[string]struct{}{}
			}
			pairIfB[pk][ifB] = struct{}{}
		}
	}

	for _, l := range existingLinks {
		recordLink(l.DeviceAID, l.DeviceBID, l.InterfaceA, l.InterfaceB, l.Status)
	}

	for _, c := range candidates {
		if c.deviceA == c.deviceB || c.deviceA <= 0 || c.deviceB <= 0 {
			continue
		}
		a, b, ifA, ifB := canonicalPair(c.deviceA, c.deviceB, c.interfaceA, c.interfaceB)
		pk := pairKey{a, b}
		if _, ok := confirmedWithoutIface[pk]; ok {
			continue
		}
		if _, ok := exactSeen[exactLinkKey{a, b, ifA, ifB}]; ok {
			continue
		}
		// Avoid adding a half-specified suggestion (e.g. from description) when that exact
		// interface on that pair already has a link (confirmed, suggested, or rejected).
		if ifA != "" && ifB == "" {
			if _, ok := pairIfA[pk][ifA]; ok {
				continue
			}
		}
		if ifB != "" && ifA == "" {
			if _, ok := pairIfB[pk][ifB]; ok {
				continue
			}
		}

		n, err := q.InsertSuggestedLink(ctx, store.InsertSuggestedLinkParams{
			DeviceAID:  a,
			InterfaceA: ifA,
			DeviceBID:  b,
			InterfaceB: ifB,
			Reason:     c.reason,
		})
		if err != nil {
			return 0, fmt.Errorf("insert suggested link: %w", err)
		}
		recordLink(a, b, ifA, ifB, "sugerida")
		if n > 0 {
			created++
		}
	}
	return created, nil
}

func decodeAttrs(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return m
}

func attrString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func parseAddrFlexible(raw string) (netip.Addr, bool) {
	if raw == "" {
		return netip.Addr{}, false
	}
	if a, err := netip.ParseAddr(raw); err == nil {
		return a.Unmap(), true
	}
	if p, err := netip.ParsePrefix(raw); err == nil {
		a := p.Addr().Unmap()
		if p.Bits() == a.BitLen() {
			return a, true
		}
	}
	return netip.Addr{}, false
}

func isPointToPoint(p netip.Prefix) bool {
	if p.Addr().Is4() {
		return p.Bits() == 30 || p.Bits() == 31
	}
	if p.Addr().Is6() {
		return p.Bits() == 126 || p.Bits() == 127
	}
	return false
}

func suggestFromP2PSubnets(ips []ipRecord) []linkCandidate {
	byPrefix := make(map[netip.Prefix][]ipRecord)
	for _, rec := range ips {
		if isPointToPoint(rec.prefix) {
			byPrefix[rec.prefix] = append(byPrefix[rec.prefix], rec)
		}
	}
	prefixes := make([]netip.Prefix, 0, len(byPrefix))
	for p := range byPrefix {
		prefixes = append(prefixes, p)
	}
	sort.Slice(prefixes, func(i, j int) bool { return prefixes[i].String() < prefixes[j].String() })

	var out []linkCandidate
	for _, pfx := range prefixes {
		recs := byPrefix[pfx]
		byDev := make(map[int64]ipRecord)
		for _, r := range recs {
			if _, exists := byDev[r.deviceID]; !exists {
				byDev[r.deviceID] = r
			}
		}
		if len(byDev) != 2 {
			continue
		}
		pair := make([]ipRecord, 0, 2)
		for _, r := range byDev {
			pair = append(pair, r)
		}
		if pair[0].deviceID > pair[1].deviceID {
			pair[0], pair[1] = pair[1], pair[0]
		}
		if pair[0].addr == pair[1].addr {
			continue
		}
		out = append(out, linkCandidate{
			deviceA:    pair[0].deviceID,
			interfaceA: pair[0].iface,
			deviceB:    pair[1].deviceID,
			interfaceB: pair[1].iface,
			reason:     fmt.Sprintf("Mesma sub-rede ponto a ponto %s (%s e %s)", pfx.String(), pair[0].addr.String(), pair[1].addr.String()),
		})
	}
	return out
}

func suggestFromBGPPeers(ips []ipRecord, bgps []bgpRecord) []linkCandidate {
	ipsByAddr := make(map[netip.Addr][]ipRecord)
	ipsByDev := make(map[int64][]ipRecord)
	for _, rec := range ips {
		if rec.prefix.Bits() >= rec.addr.BitLen() {
			continue
		}
		ipsByAddr[rec.addr] = append(ipsByAddr[rec.addr], rec)
		ipsByDev[rec.deviceID] = append(ipsByDev[rec.deviceID], rec)
	}

	var out []linkCandidate
	for _, peer := range bgps {
		remoteMatches := ipsByAddr[peer.remote]
		localIPs := ipsByDev[peer.deviceID]
		if len(remoteMatches) == 0 || len(localIPs) == 0 {
			continue
		}
		for _, rem := range remoteMatches {
			if rem.deviceID == peer.deviceID {
				continue
			}
			for _, loc := range localIPs {
				if loc.addr == rem.addr {
					continue
				}
				if loc.prefix.Contains(rem.addr) && rem.prefix.Contains(loc.addr) {
					out = append(out, linkCandidate{
						deviceA:    peer.deviceID,
						interfaceA: loc.iface,
						deviceB:    rem.deviceID,
						interfaceB: rem.iface,
						reason:     fmt.Sprintf("Peer BGP %s na sub-rede compartilhada %s", rem.addr.String(), loc.prefix.String()),
					})
					break
				}
			}
		}
	}
	return out
}

type devToken struct {
	deviceID int64
	display  string
	lower    string
	runeLen  int
}

func suggestFromDescriptions(devices []store.ListDevicesForSuggestRow, ifaces []ifaceRecord) []linkCandidate {
	var tokens []devToken
	for _, d := range devices {
		name := strings.TrimSpace(d.Name)
		if n := len([]rune(name)); n >= 4 {
			tokens = append(tokens, devToken{deviceID: d.ID, display: name, lower: strings.ToLower(name), runeLen: n})
		}
		host := strings.TrimSpace(d.Hostname)
		if host != "" && !strings.EqualFold(host, name) {
			if n := len([]rune(host)); n >= 4 {
				tokens = append(tokens, devToken{deviceID: d.ID, display: name, lower: strings.ToLower(host), runeLen: n})
			}
		}
	}
	// Longest token first so e.g. "core-02" wins over "core" on overlapping spans.
	sort.Slice(tokens, func(i, j int) bool {
		if tokens[i].runeLen != tokens[j].runeLen {
			return tokens[i].runeLen > tokens[j].runeLen
		}
		return tokens[i].deviceID < tokens[j].deviceID
	})

	type mention struct {
		fromDev int64
		fromIf  string
		toDev   int64
		toName  string
	}
	var mentions []mention
	for _, ifc := range ifaces {
		matched := matchWholeWords(ifc.desc, ifc.deviceID, tokens)
		for _, tok := range matched {
			mentions = append(mentions, mention{
				fromDev: ifc.deviceID,
				fromIf:  ifc.name,
				toDev:   tok.deviceID,
				toName:  tok.display,
			})
		}
	}

	// Merge reciprocal single-interface mentions between the same pair into one link with both interfaces.
	type dirKey struct{ from, to int64 }
	byDir := make(map[dirKey][]mention)
	for _, m := range mentions {
		byDir[dirKey{m.fromDev, m.toDev}] = append(byDir[dirKey{m.fromDev, m.toDev}], m)
	}

	used := make(map[pairKey]bool)
	var out []linkCandidate
	for _, m := range mentions {
		a, b := m.fromDev, m.toDev
		if a > b {
			a, b = b, a
		}
		pk := pairKey{a, b}
		fwd := byDir[dirKey{m.fromDev, m.toDev}]
		rev := byDir[dirKey{m.toDev, m.fromDev}]
		if len(fwd) == 1 && len(rev) == 1 {
			if used[pk] {
				continue
			}
			used[pk] = true
			out = append(out, linkCandidate{
				deviceA:    m.fromDev,
				interfaceA: m.fromIf,
				deviceB:    m.toDev,
				interfaceB: rev[0].fromIf,
				reason:     fmt.Sprintf("Descrições das interfaces %s e %s mencionam os equipamentos", m.fromIf, rev[0].fromIf),
			})
			continue
		}
		out = append(out, linkCandidate{
			deviceA:    m.fromDev,
			interfaceA: m.fromIf,
			deviceB:    m.toDev,
			interfaceB: "",
			reason:     fmt.Sprintf("Descrição da interface %s menciona %s", m.fromIf, m.toName),
		})
	}
	return out
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func matchWholeWords(text string, selfDeviceID int64, tokens []devToken) []devToken {
	lower := []rune(strings.ToLower(text))
	if len(lower) == 0 {
		return nil
	}
	occupied := make([]bool, len(lower))
	matchedDev := make(map[int64]bool)
	var out []devToken

	for _, tok := range tokens {
		if tok.deviceID == selfDeviceID || matchedDev[tok.deviceID] {
			continue
		}
		needle := []rune(tok.lower)
		if len(needle) > len(lower) {
			continue
		}
		for i := 0; i <= len(lower)-len(needle); i++ {
			if !runesEqual(lower[i:i+len(needle)], needle) {
				continue
			}
			if i > 0 && isWordRune(lower[i-1]) {
				continue
			}
			end := i + len(needle)
			if end < len(lower) && isWordRune(lower[end]) {
				continue
			}
			overlap := false
			for j := i; j < end; j++ {
				if occupied[j] {
					overlap = true
					break
				}
			}
			if overlap {
				continue
			}
			for j := i; j < end; j++ {
				occupied[j] = true
			}
			matchedDev[tok.deviceID] = true
			out = append(out, tok)
			break
		}
	}
	return out
}

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
