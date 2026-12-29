//nolint:misspell // Portuguese API names and fixtures.
package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mimic/internal/network/store"
)

// A device that is not shown to the AI, like the router of a customer, does not exist for any tool.
func TestHiddenDeviceDoesNotExistForAI(t *testing.T) {
	f := setup(t)
	const name, text = "CLIENTE-X", "/interface ethernet\nset ether1 comment=TEXTO-CLIENTE\n/ip address\nadd address=198.51.100.1/30 interface=ether1"
	id := f.backup(1, 1, "/ip address\nadd address=192.0.2.1/30 interface=ether1", true)
	f.exec(`UPDATE devices SET name=$1 WHERE id=2`, name)
	f.exec(`DELETE FROM devices WHERE id=3`)
	old := f.backup(2, 1, text, true)
	current := f.backup(2, 2, text+"\n#", true)
	f.exec(`INSERT INTO links(device_a_id,device_b_id,interface_a,origin,status) VALUES (1,2,'ether1','usuario','confirmada')`)
	f.exec(`INSERT INTO paths(name,kind) VALUES ('Principal','principal')`)
	f.exec(`INSERT INTO path_hops(path_id,position,device_id) VALUES (1,0,1),(1,1,2)`)
	f.exec(`INSERT INTO findings(fingerprint,title,description,severity,category,confidence) VALUES ('x','CLIENTE-X exposto','d','alta','c','alta')`)
	f.exec(`INSERT INTO finding_devices(finding_id,device_id) VALUES (1,2)`)
	c := f.connect("read_write")
	reply := func(r *mcp.CallToolResult) string {
		raw, _ := json.Marshal(r)
		return string(raw)
	}
	calls := []struct {
		tool string
		args object
	}{
		{"listar_dispositivos", object{}}, {"resumo_dispositivo", object{"dispositivo_id": 2}}, {"resumo_dispositivo", object{"nome": "cliente"}},
		{"situacao_da_fila", object{}}, {"ler_configuracao", object{"backup_id": current}}, {"ler_configuracao", object{"backup_id": old}},
		{"comparar_backups", object{"backup_id_antigo": old, "backup_id_novo": current}},
		{"buscar_configuracao", object{"texto": "ether1"}}, {"consultar_inventario", object{"dispositivo_id": 2}},
		{"listar_caminhos", object{}}, {"mapear_vizinhanca", object{}}, {"mapear_vizinhanca", object{"dispositivo_id": 2}}, {"listar_achados", object{}},
	}
	seen := func() (n int) {
		for _, x := range calls {
			if r := reply(c.invoke(x.tool, x.args)); strings.Contains(r, name) || strings.Contains(r, "TEXTO-CLIENTE") {
				n++
			}
		}
		return
	}
	if seen() < 6 {
		t.Fatal("the fixture must be visible before it is hidden, or this test proves nothing")
	}

	f.exec(`UPDATE devices SET ai_visible=false WHERE id=2`)
	if err := store.New(f.db).HoldHiddenBackups(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, x := range calls {
		if r := reply(c.invoke(x.tool, x.args)); strings.Contains(r, name) || strings.Contains(r, "TEXTO-CLIENTE") || strings.Contains(r, "198.51.100") {
			t.Errorf("%s %v shows the hidden device: %s", x.tool, x.args, r)
		}
	}
	for tool, args := range map[string]object{
		"registrar_ligacao": {"dispositivo_a_id": 1, "dispositivo_b_id": 2, "interface_a": "ether9"},
		"registrar_caminho": {"nome": "Outro", "tipo": "reserva", "dispositivo_ids": []int64{1, 2}},
		"registrar_achado":  finding(current),
	} {
		if r := c.invoke(tool, args); !r.IsError {
			t.Errorf("%s accepted the hidden device", tool)
		}
	}
	if next := c.call("proximo_da_fila", object{}); next["backup_id"] != float64(id) {
		t.Errorf("queue offered %v", next["backup_id"])
	}

	box := NewToolbox(f.db)
	for tool, args := range map[string]string{"listar_dispositivos": `{}`, "resumo_dispositivo": `{"dispositivo_id":2}`, "consultar_portas": `{"texto":"ether1"}`, "mapear_vizinhanca": `{}`, "listar_caminhos": `{}`, "enderecos_livres": `{}`} {
		out, _ := box.Call(t.Context(), 1, tool, json.RawMessage(args))
		if strings.Contains(out, name) || strings.Contains(out, "TEXTO-CLIENTE") || strings.Contains(out, "198.51.100") {
			t.Errorf("chat %s shows the hidden device: %s", tool, out)
		}
	}
	// The person is told that one more device was not checked, because an address may be in use there.
	if out, _ := box.Call(t.Context(), 1, "enderecos_livres", json.RawMessage(`{}`)); !strings.Contains(out, `"equipamentos_sem_leitura":1`) {
		t.Errorf("hidden device not counted: %s", out)
	}
}
