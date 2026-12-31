//nolint:misspell // Portuguese API names and fixtures.
package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mimic/internal/network/diagnostics"
)

func TestDiagnosticOnRequest(t *testing.T) {
	f := setup(t)
	f.exec(`INSERT INTO public.nodes(id,name) VALUES (71,'a'),(73,'c')`)
	f.exec(`UPDATE devices SET node_id=70+id WHERE id IN (1,3)`)
	f.backup(1, 1, "a", true)
	f.backup(2, 1, "a", true)
	f.backup(3, 1, "HELD-TEXT", false)
	visits := 0
	var failure error
	f.answer = func(_ context.Context, id int64, in diagnostics.Request) ([]diagnostics.Answer, error) {
		visits++
		if id != 71 || in.Address != "192.0.2.1" {
			t.Error(id, in)
		}
		lines := strings.Split(strings.Repeat(strings.Repeat("x", 99)+"\n", 600)+"last", "\n")
		return []diagnostics.Answer{{Kind: "log", Lines: lines}, {Kind: "arp", Lines: lines}, {Kind: "bgp", Error: "recusado"}}, failure
	}
	args := func(id int, kinds ...string) object {
		return object{"dispositivo_id": id, "consultas": kinds, "ip": "192.0.2.1"}
	}
	rw := f.connect("read_write")
	list := rw.call("diagnosticar_equipamento", args(1, "log", "arp", "bgp"))["respostas"].([]any)
	last := func(i int) any { l := list[i].(object)["linhas"].([]any); return l[len(l)-1] }
	if last(0) != "last" || last(1) == "last" || list[0].(object)["linhas_omitidas"] == nil || list[2].(object)["erro"] != "recusado" {
		t.Error("wrong cut")
	}
	const refused = "Usuário ou senha incorretos."
	failure = diagnostics.Refusal(refused)
	if r := rw.invoke("diagnosticar_equipamento", args(1, "log")); !r.IsError || r.Content[0].(*mcp.TextContent).Text != refused {
		t.Error("refusal not shown")
	}

	visits = 0
	ro := f.connect("read")
	if !ro.invoke("diagnosticar_equipamento", args(1, "log")).IsError {
		t.Error("read token entered a device")
	}
	for name, in := range map[string]object{"command": args(1, "/system reboot"), "none": args(1), "repeated": args(1, "log", "log"),
		"without SSH": args(2, "log"), "held": args(3, "log"), "too many": args(1, "log", "arp", "bgp", "ospf", "saude", "rota")} {
		if !rw.invoke("diagnosticar_equipamento", in).IsError {
			t.Error("accepted", name)
		}
	}
	f.exec(`UPDATE devices SET ai_visible=false WHERE id=1`)
	if !rw.invoke("diagnosticar_equipamento", args(1, "log")).IsError || visits != 0 {
		t.Error("hidden device", visits)
	}
	var n int
	if err := f.db.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action='mcp.acesso_ao_equipamento'`).Scan(&n); err != nil || n != 2 {
		t.Error("audit", n, err)
	}
	var b busy
	if !b.enter(1) || b.enter(1) || !b.enter(2) {
		t.Error("two visits at once")
	}
	b.leave(1)
	if !b.enter(1) {
		t.Error("still busy")
	}
}
