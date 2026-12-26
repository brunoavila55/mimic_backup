package mcpserver

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/store"
)

type freeInput struct {
	device
	Block string `json:"bloco,omitempty" jsonschema:"Bloco IPv4 onde procurar, como 192.0.2.0/24. Omita para ver primeiro os blocos já usados em ligações ponto a ponto"`
	Size  int    `json:"tamanho,omitempty" jsonschema:"Máscara da sub-rede procurada, de 24 a 32. O padrão é 30"`
}

// span is a range of IPv4 addresses, both ends included.
type span struct{ first, last uint32 }

// mention is one address of a configuration. host is false for a network, like the destination of a route.
type mention struct {
	span
	bits int // of the network, 32 for a single address
	host bool
}

var (
	addresses = regexp.MustCompile(`\b(\d{1,3}(?:\.\d{1,3}){3})(?:/(\d{1,2})\b|\s+(255\.\d{1,3}\.\d{1,3}\.\d{1,3})\b|\s+(\d{1,2})(?:\s|$)|\s*-\s*(\d{1,3}(?:\.\d{1,3}){3})\b)?`)
	// Huawei writes the mask as a bare number, but only here. Elsewhere the number is a metric or an ID.
	bareMask = regexp.MustCompile(`(?:ip address|route-static(?: vpn-instance \S+)?)\s+$`)
	// Cisco and Huawei write the ends of a pool side by side.
	pool      = regexp.MustCompile(`(?i)\b(?:pool|section|range)\b.*?\b(\d{1,3}(?:\.\d{1,3}){3})\s+(?:to\s+)?(\d{1,3}(?:\.\d{1,3}){3})\b`)
	continued = regexp.MustCompile(`\\\r?\n\s*`) // RouterOS breaks a line anywhere, even inside an address
)

func number(s string) (uint32, bool) {
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is4() {
		return 0, false
	}
	b := a.As4()
	return binary.BigEndian.Uint32(b[:]), true
}

func address(n uint32) netip.Addr {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], n)
	return netip.AddrFrom4(b)
}

func network(n uint32, bits int) span {
	size := uint32(uint64(1)<<(32-bits) - 1)
	return span{n &^ size, n | size}
}

// mentions finds every IPv4 address of a configuration, with its network when the text says it.
func mentions(text string) []mention {
	var out []mention
	for line := range strings.Lines(continued.ReplaceAllString(text, "")) {
		for _, m := range addresses.FindAllStringSubmatchIndex(line, -1) {
			group := func(i int) string {
				if m[2*i] < 0 {
					return ""
				}
				return line[m[2*i]:m[2*i+1]]
			}
			ip, ok := number(group(1))
			if !ok {
				continue
			}
			if last, ok := number(group(5)); ok && last >= ip {
				out = append(out, mention{span{ip, last}, 32, true})
				continue
			}
			bits := 32
			if s := group(2); s != "" {
				bits, _ = strconv.Atoi(s)
			} else if mask, ok := number(group(3)); ok {
				if ones := prefixBits(mask); ones >= 0 {
					bits = ones
				}
			} else if s := group(4); s != "" && bareMask.MatchString(line[:m[0]]) {
				bits, _ = strconv.Atoi(s)
			}
			if bits > 32 {
				bits = 32
			}
			n := network(ip, bits)
			out = append(out, mention{n, bits, bits >= 31 || n.first != ip})
		}
		if m := pool.FindStringSubmatch(line); m != nil {
			first, ok1 := number(m[1])
			last, ok2 := number(m[2])
			if ok1 && ok2 && first < last && prefixBits(last) < 0 {
				out = append(out, mention{span{first, last}, 32, true})
			}
		}
	}
	return out
}

// prefixBits returns the size of a mask, or -1 when it is not one.
func prefixBits(mask uint32) int {
	for bits := range 33 {
		if mask == ^uint32(uint64(1)<<(32-bits)-1) {
			return bits
		}
	}
	return -1
}

// occupies says whether a mention makes its addresses unavailable inside the block. A network as large as
// the block or larger is only a route or a filter about it. When in doubt, the address counts as used.
func (m mention) occupies(block span, bits int) bool {
	return m.last >= block.first && m.first <= block.last && (m.host || m.bits > bits)
}

// free lists the first subnets without any used address, and how many there are.
func free(block span, size int, used []span, limit int) (list []span, total int) {
	slices.SortFunc(used, func(a, b span) int { return cmp.Compare(a.first, b.first) })
	step := uint64(1) << (32 - size)
	i, reach, seen := 0, uint32(0), false
	for at := uint64(block.first); at <= uint64(block.last); at += step {
		n := span{uint32(at), uint32(at + step - 1)}
		for i < len(used) && used[i].first <= n.last {
			reach, seen = max(reach, used[i].last), true
			i++
		}
		if seen && reach >= n.first {
			continue
		}
		total++
		if len(list) < limit {
			list = append(list, n)
		}
	}
	return list, total
}

const freeWarning = "Livre só quer dizer que não aparece nas configurações lidas nem está reservado no Mimic. Confirme com ping e com o controle de endereços antes de usar."

func (s *server) freeAddresses(ctx context.Context, _ call, in freeInput) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if in.Size == 0 {
		in.Size = 30
	}
	if in.Size < 24 || in.Size > 32 {
		return nil, advice("Informe o tamanho entre 24 e 32.")
	}
	id, err := s.resolve(ctx, in.device, true)
	if err != nil {
		return nil, err
	}
	var block netip.Prefix
	if in.Block != "" {
		block, err = netip.ParsePrefix(strings.TrimSpace(in.Block))
		if err != nil || !block.Addr().Is4() || block.Bits() < 16 || block.Bits() > in.Size {
			return nil, advice("Informe um bloco IPv4 entre /16 e o tamanho procurado, como 192.0.2.0/24.")
		}
		block = block.Masked()
	}

	type usage struct {
		Block    string   `json:"bloco"`
		Links    int      `json:"enderecos_ponto_a_ponto"`
		Here     bool     `json:"no_equipamento_informado"`
		Examples []string `json:"exemplos"`
	}
	blocks := map[uint32]*usage{}
	var used []span
	read := 0
	for next := int64(0); ; {
		b, err := s.q.MCPSearchNext(ctx, store.MCPSearchNextParams{FirstID: next})
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return nil, err
		}
		next = b.DeviceID + 1
		read++
		for _, m := range mentions(b.MaskedText) {
			if in.Block != "" {
				first, _ := number(block.Addr().String())
				if m.occupies(network(first, block.Bits()), block.Bits()) {
					used = append(used, m.span)
				}
				continue
			}
			if !m.host || m.bits != 30 && m.bits != 31 {
				continue
			}
			around := network(m.first, 24)
			u := blocks[around.first]
			if u == nil {
				u = &usage{Block: address(around.first).String() + "/24"}
				blocks[around.first] = u
			}
			u.Links++
			u.Here = u.Here || b.DeviceID == id
			if example := address(m.first).String() + "/" + strconv.Itoa(m.bits); len(u.Examples) < 3 && !slices.Contains(u.Examples, example) {
				u.Examples = append(u.Examples, example)
			}
		}
	}
	unread, err := s.q.AssistantUnreadable(ctx)
	if err != nil {
		return nil, err
	}
	out := object{"equipamentos_conferidos": read, "equipamentos_sem_leitura": unread, "aviso": freeWarning}
	if in.Block == "" {
		list := make([]*usage, 0, len(blocks))
		for _, u := range blocks {
			list = append(list, u)
		}
		slices.SortFunc(list, func(a, b *usage) int {
			if a.Here != b.Here {
				if a.Here {
					return -1
				}
				return 1
			}
			return cmp.Or(cmp.Compare(b.Links, a.Links), cmp.Compare(a.Block, b.Block))
		})
		out["blocos_com_ponto_a_ponto"] = list[:min(len(list), 20)]
		return out, nil
	}
	first, _ := number(block.Addr().String())
	// What people set apart in the address plan is not in any backup yet.
	reservations, err := s.q.IpamReservations(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range reservations {
		if from, ok := number(r.Prefix.Addr().String()); ok && r.Prefix.Overlaps(block) {
			used = append(used, network(from, r.Prefix.Bits()))
		}
	}
	found, total := free(network(first, block.Bits()), in.Size, used, 10)
	subnets := []object{}
	for _, n := range found {
		a, b := n.first, n.last
		if in.Size < 31 { // the ends are the network and the broadcast
			a, b = a+1, b-1
		}
		subnets = append(subnets, object{"rede": address(n.first).String() + "/" + strconv.Itoa(in.Size), "primeiro_ip": address(a), "ultimo_ip": address(b)})
	}
	out["bloco"], out["livres"], out["total_livres"] = block.String(), subnets, total
	return out, nil
}
