//nolint:misspell // Portuguese tool names.
package mcpserver

import (
	"net/netip"
	"strconv"
	"strings"
	"testing"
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

func TestToolboxReadsOnlyWhatWasReleased(t *testing.T) {
	f := setup(t)
	f.backup(1, 1, "/ip address\nadd address=192.0.2.1/30 interface=ether1 comment=\"PTP Sul\"\nadd address=192.0.2.5/30 interface=ether2\ncore", true)
	held := f.backup(3, 1, "HELD-TEXT 192.0.2.9/30\nHELD-HOST", false)
	b := NewToolbox(f.db)
	call := func(name, args string) string {
		t.Helper()
		text, failed := b.Call(t.Context(), 1, name, []byte(args))
		checkSafe(t, text)
		if failed {
			t.Fatalf("%s: %s", name, text)
		}
		return text
	}
	for _, name := range []string{"listar_dispositivos", "listar_caminhos", "mapear_vizinhanca", "enderecos_livres"} {
		call(name, "")
	}
	if text := call("enderecos_livres", `{"dispositivo_id":1}`); !strings.Contains(text, `"bloco":"192.0.2.0/24"`) || !strings.Contains(text, `"no_equipamento_informado":true`) {
		t.Error("blocks in use:", text)
	}
	text := call("enderecos_livres", `{"bloco":"192.0.2.0/28"}`)
	if !strings.Contains(text, `"rede":"192.0.2.8/30"`) || !strings.Contains(text, `"primeiro_ip":"192.0.2.9"`) || !strings.Contains(text, `"equipamentos_sem_leitura":2`) {
		t.Error("free subnets:", text)
	}
	if _, err := f.db.Exec(t.Context(), "INSERT INTO ipam_reservations(prefix,name,created_by) VALUES ('192.0.2.8/30','new link',1)"); err != nil {
		t.Fatal(err)
	}
	if text = call("enderecos_livres", `{"bloco":"192.0.2.0/28"}`); strings.Contains(text, "192.0.2.8/30") || !strings.Contains(text, `"rede":"192.0.2.12/30"`) {
		t.Error("offered a reserved subnet:", text)
	}
	for _, args := range []string{`{"dispositivo_id":1,"texto":"ptp"}`, `{"texto":"192.0.2.1"}`} {
		if text := call("consultar_portas", args); !strings.Contains(text, `"porta":"ether1"`) || strings.Contains(text, "ether2") {
			t.Error("ports:", args, text)
		}
	}
	if text := call("consultar_portas", `{"texto":"192.0.2.9"}`); !strings.Contains(text, `"total":0`) {
		t.Error("ports of a file not released:", text)
	}
	for name, args := range map[string]string{
		"ler_configuracao": `{"backup_id":` + strconv.FormatInt(held, 10) + `}`, "registrar_ligacao": `{}`, "proximo_da_fila": `{}`,
		"resumo_dispositivo": `{"dispositivo_id":"1"}`, "listar_dispositivos": `{"outro":1}`, "enderecos_livres": `{"bloco":"2001:db8::/32"}`,
		"consultar_portas": `{"texto":`, "mapear_vizinhanca": `{"dispositivo_id":true}`,
	} {
		if text, failed := b.Call(t.Context(), 1, name, []byte(args)); !failed {
			t.Errorf("%s accepted %s: %s", name, args, text)
		} else {
			checkSafe(t, text)
		}
	}
	var users, tokens int
	if err := f.db.QueryRow(t.Context(), `SELECT count(user_id), count(token_id) FROM audit_log WHERE action LIKE 'chat.%'`).Scan(&users, &tokens); err != nil || users < 7 || tokens != 0 {
		t.Error("audit", users, tokens, err)
	}
}
