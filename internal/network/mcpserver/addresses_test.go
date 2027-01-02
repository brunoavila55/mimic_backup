//nolint:misspell // Portuguese tool names.
package mcpserver

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func block(t *testing.T, s string) (span, int) {
	t.Helper()
	p := netip.MustParsePrefix(s)
	n, ok := number(p.Addr().String())
	if !ok {
		t.Fatal(s)
	}
	return network(n, p.Bits()), p.Bits()
}

func firstFree(t *testing.T, text, where string, size int) (string, int) {
	t.Helper()
	b, bits := block(t, where)
	var used []span
	for _, m := range mentions(text) {
		if m.occupies(b, bits) {
			used = append(used, m.span)
		}
	}
	list, total := free(b, size, used, 1)
	if len(list) == 0 {
		return "", total
	}
	return address(list[0].first).String(), total
}

func TestFreeSubnets(t *testing.T) {
	for name, c := range map[string]struct {
		text, block string
		size        int
		first       string
		total       int
	}{
		"empty":                        {"", "192.0.2.0/28", 30, "192.0.2.0", 4},
		"interface with a prefix":      {"add address=192.0.2.1/30 interface=x network=192.0.2.0", "192.0.2.0/28", 30, "192.0.2.4", 3},
		"interface with a mask":        {" ip address 192.0.2.2 255.255.255.252", "192.0.2.0/28", 30, "192.0.2.4", 3},
		"Huawei mask as a number":      {" ip address 192.0.2.9 29\n", "192.0.2.0/28", 30, "192.0.2.0", 2},
		"number that is not a mask":    {"server 192.0.2.9 28 weight", "192.0.2.0/28", 30, "192.0.2.0", 3},
		"point to point of two":        {"address 192.0.2.0/31", "192.0.2.0/30", 31, "192.0.2.2", 1},
		"single neighbor":              {"peer 192.0.2.5 as-number 64500", "192.0.2.0/29", 30, "192.0.2.0", 1},
		"range":                        {"add name=p ranges=192.0.2.2-192.0.2.9", "192.0.2.0/28", 30, "192.0.2.12", 1},
		"pool ends side by side":       {"section 0 192.0.2.2 192.0.2.9", "192.0.2.0/28", 30, "192.0.2.12", 1},
		"route to part of the block":   {"dst-address=192.0.2.0/29 gateway=198.51.100.1", "192.0.2.0/28", 30, "192.0.2.8", 2},
		"filter about the whole block": {"src-address=192.0.2.0/24 permit 192.0.2.0/28", "192.0.2.0/28", 30, "192.0.2.0", 4},
		"block is a LAN":               {"address=192.0.2.1/24", "192.0.2.0/28", 30, "", 0},
		"line broken in the address":   {"add address=192.0.\\\r\n    2.1/30 interface=x", "192.0.2.0/29", 30, "192.0.2.4", 1},
		"default route":                {"0.0.0.0/0 0.0.0.0 0.0.0.0", "192.0.2.0/29", 30, "192.0.2.0", 2},
		"end of the address space":     {"", "255.255.255.0/24", 30, "255.255.255.0", 64},
	} {
		if first, total := firstFree(t, c.text, c.block, c.size); first != c.first || total != c.total {
			t.Errorf("%s: got %q and %d free, want %q and %d", name, first, total, c.first, c.total)
		}
	}
}

func TestPortsAndSubnetsReadOnlyWhatWasReleased(t *testing.T) {
	f := setup(t)
	f.backup(1, 1, "/ip address\nadd address=192.0.2.1/30 interface=ether1 comment=\"PTP Sul\"\nadd address=192.0.2.5/30 interface=ether2\ncore", true)
	f.backup(3, 1, "HELD-TEXT 192.0.2.9/30\nHELD-HOST", false)
	c := f.connect("read_write")
	call := func(name string, args object) string {
		t.Helper()
		r := c.invoke(name, args)
		raw, err := json.Marshal(r)
		if err != nil || r.IsError {
			t.Fatalf("%s: %s %v", name, raw, err)
		}
		text := r.Content[0].(*mcp.TextContent).Text
		checkSafe(t, text)
		return text
	}
	if text := call("enderecos_livres", object{"dispositivo_id": 1}); !strings.Contains(text, `"bloco":"192.0.2.0/24"`) || !strings.Contains(text, `"no_equipamento_informado":true`) {
		t.Error("blocks in use:", text)
	}
	text := call("enderecos_livres", object{"bloco": "192.0.2.0/28"})
	if !strings.Contains(text, `"rede":"192.0.2.8/30"`) || !strings.Contains(text, `"primeiro_ip":"192.0.2.9"`) || !strings.Contains(text, `"equipamentos_sem_leitura":2`) {
		t.Error("free subnets:", text)
	}
	f.exec("INSERT INTO ipam_reservations(prefix,name,created_by) VALUES ('192.0.2.8/30','new link',1)")
	if text = call("enderecos_livres", object{"bloco": "192.0.2.0/28"}); strings.Contains(text, "192.0.2.8/30") || !strings.Contains(text, `"rede":"192.0.2.12/30"`) {
		t.Error("offered a reserved subnet:", text)
	}
	for _, args := range []object{{"dispositivo_id": 1, "texto": "ptp"}, {"texto": "192.0.2.1"}} {
		if text := call("consultar_portas", args); !strings.Contains(text, `"porta":"ether1"`) || strings.Contains(text, "ether2") {
			t.Error("ports:", args, text)
		}
	}
	if text := call("consultar_portas", object{"texto": "192.0.2.9"}); !strings.Contains(text, `"total":0`) {
		t.Error("ports of a file not released:", text)
	}
	if r := c.invoke("enderecos_livres", object{"bloco": "2001:db8::/32"}); !r.IsError {
		t.Error("accepted IPv6")
	}

	// A suggested name needs a subnet that exists, and never replaces the one a person typed.
	for _, prefix := range []string{"192.0.2.8/30", "192.0.2.0/29", "abc"} {
		if r := c.invoke("nomear_sub_rede", object{"rede": prefix, "nome": "x"}); !r.IsError {
			t.Error("named", prefix)
		}
	}
	f.exec("INSERT INTO ipam_labels(prefix,name,origin) VALUES ('192.0.2.4/30','Por gente','usuario')")
	for _, name := range []string{"PTP", "PTP Sul"} {
		if text := call("nomear_sub_rede", object{"rede": "192.0.2.0/30", "nome": name}); !strings.Contains(text, `"gravado":true`) {
			t.Error(text)
		}
	}
	if text := call("nomear_sub_rede", object{"rede": "192.0.2.4/30", "nome": "Outro"}); !strings.Contains(text, `"gravado":false`) {
		t.Error(text)
	}
	var names string
	if err := f.db.QueryRow(t.Context(), "SELECT string_agg(name||':'||origin, ',' ORDER BY prefix) FROM ipam_labels").Scan(&names); err != nil || names != "PTP Sul:ia,Por gente:usuario" {
		t.Error(names, err)
	}
}
