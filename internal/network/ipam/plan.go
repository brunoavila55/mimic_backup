package ipam

import (
	"cmp"
	"net/netip"
	"slices"
)

// Range is a run of addresses of one family, both ends included.
type Range struct{ From, To netip.Addr }

func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 0x80 >> (i % 8)
	}
	a, _ := netip.AddrFromSlice(b)
	return a
}

func prefixRange(p netip.Prefix) Range { return Range{p.Masked().Addr(), lastAddr(p)} }

func (r Range) contains(o Range) bool {
	return r.From.BitLen() == o.From.BitLen() && r.From.Compare(o.From) <= 0 && o.To.Compare(r.To) <= 0
}

// Prefixes divides the range into blocks.
func (r Range) Prefixes() []netip.Prefix {
	var out []netip.Prefix
	for from := r.From; ; {
		var p netip.Prefix
		for bits := 0; bits <= from.BitLen(); bits++ {
			p = netip.PrefixFrom(from, bits)
			if p.Masked().Addr() == from && lastAddr(p).Compare(r.To) <= 0 {
				break
			}
		}
		out = append(out, p)
		last := lastAddr(p)
		if last.Compare(r.To) >= 0 {
			return out
		}
		from = last.Next()
	}
}

func (r Range) String() string {
	if p := r.Prefixes(); len(p) == 1 {
		return p[0].String()
	}
	return r.From.String() + " a " + r.To.String()
}

// Source says where an address was found.
type Source struct {
	DeviceID int64  `json:"device_id"`
	Device   string `json:"device"`
	BackupID int64  `json:"backup_id"`
	Line     int    `json:"line"`
	Address  string `json:"address,omitempty"`
	Port     string `json:"port,omitempty"`
	Comment  string `json:"comment,omitempty"`
	released bool
}

// Entry is one occupied piece of a network.
type Entry struct {
	Range
	Kind    string // interface, rota, agregado, pool, citado, reserva, rede or especial
	Name    string // of the reservation or network
	ID      int64  // of the reservation
	Sources []Source
}

// maxSources keeps a block mentioned everywhere from filling the answer.
const maxSources = 30

// Plan is the situation of one network.
type Plan struct {
	Base    netip.Prefix
	Entries []Entry
	Free    []netip.Prefix
	// UsedPercent is only calculated for IPv4.
	UsedPercent float64
	// Connected is true when an interface has this exact subnet, so what is left are single addresses.
	Connected bool
}

type device struct {
	id       int64
	name     string
	role     string
	backupID int64
	released bool
	config   Config
}

// plan calculates what is occupied inside base. Whatever covers the whole base, such as the
// route of the company block, says nothing about what is free in it and is left out.
func plan(base netip.Prefix, devices []device, fixed []Entry) Plan {
	base = base.Masked()
	whole := prefixRange(base)
	inside := func(r Range) bool { return whole.contains(r) && r != whole }
	index := map[string]int{}
	var all []Entry
	add := func(r Range, kind string, s Source) {
		key := kind + r.From.String() + "-" + r.To.String()
		i, ok := index[key]
		if !ok {
			i = len(all)
			index[key] = i
			all = append(all, Entry{Range: r, Kind: kind})
		}
		if len(all[i].Sources) < maxSources {
			all[i].Sources = append(all[i].Sources, s)
		}
	}
	for _, e := range fixed {
		if inside(e.Range) || (e.Kind == "reserva" && e.Range == whole && base.IsSingleIP()) {
			all = append(all, e)
		}
	}
	// Blocks only announced: whoever repeats them, such as BGP and its filters, says nothing new.
	announced := map[Range]bool{}
	for _, d := range devices {
		for _, m := range d.config.Mentions {
			if m.Kind == "agregado" {
				announced[m.Range] = true
			}
		}
	}
	connected := false
	for _, d := range devices {
		source := Source{DeviceID: d.id, Device: d.name, BackupID: d.backupID, released: d.released}
		for _, port := range d.config.Ports {
			for _, a := range port.Addresses {
				s := source
				s.Line, s.Address, s.Port, s.Comment = a.Line, a.Prefix.String(), port.Name, a.Comment
				if s.Comment == "" {
					s.Comment = port.Comment
				}
				subnet := prefixRange(a.Prefix)
				switch host := (Range{a.Prefix.Addr(), a.Prefix.Addr()}); {
				case inside(subnet):
					add(subnet, "interface", s)
				case whole.contains(host):
					add(host, "interface", s)
					connected = connected || subnet == whole
				}
			}
		}
		for _, m := range d.config.Mentions {
			if inside(m.Range) && (m.Kind != "citado" || !announced[m.Range]) {
				s := source
				s.Line = m.Line
				add(m.Range, m.Kind, s)
			}
		}
	}
	if connected && base.Addr().Is4() && base.Bits() <= 30 {
		all = append(all, Entry{Range: Range{whole.From, whole.From}, Kind: "especial", Name: "Endereço da rede"},
			Entry{Range: Range{whole.To, whole.To}, Kind: "especial", Name: "Broadcast"})
	}
	slices.SortStableFunc(all, func(a, b Entry) int {
		return cmp.Or(a.From.Compare(b.From), b.To.Compare(a.To), cmp.Compare(rank[a.Kind], rank[b.Kind]))
	})
	out := Plan{Base: base, Connected: connected, Entries: []Entry{}, Free: []netip.Prefix{}}
	// A mention inside something already known adds nothing. Entries come sorted, so what could
	// contain the current one is among those that have not ended yet.
	var open []Range
	for _, e := range all {
		open = slices.DeleteFunc(open, func(r Range) bool { return r.To.Less(e.From) })
		if e.Kind == "citado" && slices.ContainsFunc(open, func(r Range) bool { return r.contains(e.Range) }) {
			continue
		}
		if e.Kind != "agregado" {
			open = append(open, e.Range)
		}
		out.Entries = append(out.Entries, e)
	}
	next, done := whole.From, false
	for _, e := range out.Entries {
		if e.Kind == "agregado" {
			continue
		}
		if next.Less(e.From) {
			out.Free = append(out.Free, Range{next, e.From.Prev()}.Prefixes()...)
		}
		if next.Compare(e.To) <= 0 {
			if e.To == whole.To {
				done = true
				break
			}
			next = e.To.Next()
		}
	}
	if !done {
		out.Free = append(out.Free, Range{next, whole.To}.Prefixes()...)
	}
	if base.Addr().Is4() {
		var free uint64
		for _, p := range out.Free {
			free += 1 << (32 - p.Bits())
		}
		total := uint64(1) << (32 - base.Bits())
		out.UsedPercent = 100 * float64(total-free) / float64(total)
	}
	return out
}

var rank = map[string]int{"rede": 0, "interface": 1, "reserva": 2, "pool": 3, "rota": 4, "especial": 5, "agregado": 6, "citado": 7}

// FreeBlocks returns up to limit free blocks of the size asked, from the smallest holes first,
// so the large ones stay whole.
func (p Plan) FreeBlocks(bits, limit int) []netip.Prefix {
	holes := slices.DeleteFunc(slices.Clone(p.Free), func(f netip.Prefix) bool { return f.Bits() > bits })
	slices.SortStableFunc(holes, func(a, b netip.Prefix) int { return cmp.Compare(b.Bits(), a.Bits()) })
	out := []netip.Prefix{}
	for _, hole := range holes {
		for a := hole.Addr(); len(out) < limit; {
			block := netip.PrefixFrom(a, bits)
			out = append(out, block)
			last := lastAddr(block)
			if a = last.Next(); !a.IsValid() || !hole.Contains(a) {
				break
			}
		}
	}
	return out
}

// IsFree says whether the whole block is free.
func (p Plan) IsFree(block netip.Prefix) bool {
	return slices.ContainsFunc(p.Free, func(f netip.Prefix) bool { return f.Bits() <= block.Bits() && f.Contains(block.Addr()) })
}
