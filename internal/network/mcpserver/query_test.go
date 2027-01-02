//nolint:misspell // Portuguese API names and fixtures.
package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mimic/internal/network/backup"
	"mimic/internal/network/diagnostics"
	"mimic/internal/services/ssh/vendors"
)

func TestFreeQuery(t *testing.T) {
	f := setup(t)
	f.exec(`INSERT INTO public.nodes(id,name) VALUES (71,'a')`)
	f.exec(`UPDATE devices SET node_id=71 WHERE id=1`)
	f.backup(1, 1, "a", true)
	visits := 0
	key := []byte(strings.Repeat("k", 32))
	f.device = diagnostics.New(backup.New(f.db, key, key, 1<<20), diagnostics.Device{
		Check: func(_ context.Context, _ int64, commands []string) ([]string, error) {
			for _, c := range commands {
				if _, err := (&vendors.MikroTikDriver{}).CheckQuery(c); err != nil {
					return nil, diagnostics.Refusal(err.Error())
				}
			}
			return commands, nil
		},
		Query: func(_ context.Context, id int64, commands []string) ([]diagnostics.Result, error) {
			visits++
			if id != 71 {
				t.Error(id)
			}
			return []diagnostics.Result{{Kind: commands[0], Text: " 0 R ;;; senha Segr3do!A\r\n     name=ether1 password=Segr3do!B mtu=1500", Partial: true}}, nil
		},
	})
	ask := func(commands ...string) object { return object{"dispositivo_id": 1, "comandos": commands} }
	rw, ro := f.connect("read_write"), f.connect("read")
	text := func(r *mcp.CallToolResult) string { return r.Content[0].(*mcp.TextContent).Text }

	if r := rw.invoke("consultar_equipamento", ask("/interface print")); !r.IsError || !strings.Contains(text(r), "desligada") {
		t.Error("answered while off")
	}
	f.exec(`UPDATE devices SET live_query=true WHERE id=1`)
	if !ro.invoke("consultar_equipamento", ask("/interface print")).IsError {
		t.Error("read token entered a device")
	}
	for _, in := range []object{ask(), ask("/interface print", "/system reboot password=Segr3do!C"), ask("a", "a", "a", "a", "a", "a"), {"dispositivo_id": 2, "comandos": []string{"/interface print"}}} {
		if !rw.invoke("consultar_equipamento", in).IsError {
			t.Error("accepted", in)
		}
	}
	if visits != 0 {
		t.Fatal("entered", visits)
	}

	opened := rw.call("abrir_caso", object{"problema": "x", "dispositivo_ids": []int{1}})["caso_id"]
	in := ask("/interface print where name=ether1")
	in["caso_id"] = opened
	r := rw.invoke("consultar_equipamento", in)
	if r.IsError || strings.Contains(text(r), "Segr3do") || !strings.Contains(text(r), "ether1") || !strings.Contains(text(r), "parou de ler") {
		t.Error(text(r))
	}
	checks := rw.call("ler_caso", object{"caso_id": opened})["consultas"].([]any)
	if k := checks[0].(object); k["consulta"] != "comando" || k["alvo"] != "/interface print where name=ether1" {
		t.Error(k)
	}
	var ran, refused string
	if err := f.db.QueryRow(t.Context(), `SELECT (SELECT target FROM audit_log WHERE action='mcp.comando_executado'),(SELECT target FROM audit_log WHERE action='mcp.comando_recusado')`).Scan(&ran, &refused); err != nil {
		t.Fatal(err)
	}
	if ran != "core-a: /interface print where name=ether1" || !strings.Contains(refused, "/system reboot") || strings.Contains(refused, "Segr3do") {
		t.Error(ran, refused)
	}
	f.exec(`UPDATE devices SET ai_visible=false WHERE id=1`)
	if !rw.invoke("consultar_equipamento", ask("/interface print")).IsError || visits != 1 {
		t.Error("hidden device", visits)
	}
}
