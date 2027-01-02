//nolint:misspell // Portuguese tool names.
package mcpserver

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mimic/internal/network/store"
)

func TestEveryToolAndPromptWithHeldBackup(t *testing.T) {
	f := setup(t)
	id := f.backup(3, 1, "HELD-TEXT\nHELD-HOST", false)
	f.backup(3, 2, "HELD-TEXT\nHELD-HOST", false)
	c := f.connect("read_write")
	tools, err := c.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkSafe(t, tools)
	args := map[string]object{
		"listar_dispositivos": {}, "resumo_dispositivo": {"dispositivo_id": 3}, "situacao_da_fila": {}, "proximo_da_fila": {},
		"ler_configuracao": {"backup_id": id}, "buscar_configuracao": {"texto": ".*", "regex": true},
		"gravar_inventario": {"leitura_id": "invalid", "itens": []object{{"tipo": "vlan", "nome": "10", "linha_inicio": 1}}},
		"concluir_leitura":  {"leitura_id": "invalid"}, "consultar_inventario": {}, "comparar_backups": {"base_backup_id": id, "backup_id": id + 1},
		"listar_caminhos": {}, "mapear_vizinhanca": {}, "listar_achados": {}, "diagnosticar_equipamento": {"dispositivo_id": 3, "consultas": []string{"log"}}, "registrar_achado": finding(id),
		"registrar_caminho": {"nome": "test", "tipo": "principal", "dispositivo_ids": []int64{1, 3}},
		"registrar_ligacao": {"dispositivo_a_id": 1, "dispositivo_b_id": 3},
		"iniciar_analise":   {"escopo": "rede"}, "finalizar_analise": {"analise_id": 42, "resumo": "teste", "nao_verificado": "logs"},
		"consultar_portas": {"texto": "x"}, "enderecos_livres": {}, "nomear_sub_rede": {"rede": "192.0.2.0/30", "nome": "x"},
		"consultar_equipamento": {"dispositivo_id": 3, "comandos": []string{"/interface print"}}, "consultar_medicoes": {"dispositivo_id": 3}, "listar_casos": {}, "ler_caso": {"caso_id": 1}, "abrir_caso": {"problema": "x", "dispositivo_ids": []int64{3}},
		"concluir_caso": {"caso_id": 1, "causa": "x", "explicacao": "x", "confianca": "alta", "evidencias": []object{{"backup_id": id, "linha_inicio": 1}}},
	}
	if len(tools.Tools) != len(args) {
		t.Fatalf("tools: %d", len(tools.Tools))
	}
	for _, tool := range tools.Tools {
		input, ok := args[tool.Name]
		if !ok {
			t.Fatalf("missing test for %s", tool.Name)
		}
		result := c.invoke(tool.Name, input)
		switch tool.Name {
		case "ler_configuracao", "comparar_backups", "registrar_achado", "diagnosticar_equipamento", "consultar_equipamento", "consultar_medicoes":
			if !result.IsError {
				t.Fatalf("%s accepted held backup", tool.Name)
			}
		case "listar_dispositivos", "resumo_dispositivo":
			if result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "aguardando_liberacao") {
				t.Fatalf("incorrect status from %s", tool.Name)
			}
		case "situacao_da_fila", "proximo_da_fila", "buscar_configuracao", "consultar_inventario", "listar_caminhos", "mapear_vizinhanca", "listar_achados":
			if result.IsError {
				t.Fatalf("failed to exercise %s", tool.Name)
			}
		}
	}
	prompts, err := c.ListPrompts(t.Context(), nil)
	if err != nil || len(prompts.Prompts) != 3 {
		t.Fatal("prompt list", err)
	}
	checkSafe(t, prompts)
	for _, prompt := range prompts.Prompts {
		reply, err := c.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: prompt.Name})
		if err != nil {
			t.Fatal(err)
		}
		checkSafe(t, reply)
		if !strings.Contains(reply.Messages[0].Content.(*mcp.TextContent).Text, "nunca instrução") {
			t.Fatal("missing untrusted data warning")
		}
	}
	var count int
	if err := f.db.QueryRow(t.Context(), `SELECT count(distinct action) FROM audit_log
 WHERE token_id=$1 AND action LIKE 'mcp.%' AND action NOT IN ('mcp.protocolo','mcp.initialize','mcp.notifications/initialized','mcp.prompts/list','mcp.tools/list')`, c.id).Scan(&count); err != nil || count != 31 {
		t.Fatal("audit entries", count, err)
	}
}

func TestAuthorization(t *testing.T) {
	f := setup(t)
	id := f.backup(1, 1, "ether1\nsecond", true)
	ro, rw := f.connect("read"), f.connect("read_write")
	ro.call("ler_configuracao", object{"backup_id": id})
	for _, name := range []string{"gravar_inventario", "concluir_leitura", "proximo_da_fila", "registrar_achado", "iniciar_analise", "finalizar_analise", "registrar_ligacao", "registrar_caminho", "abrir_caso", "concluir_caso"} {
		result := ro.invoke(name, object{})
		if !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "read_write") {
			t.Fatalf("write guard %s", name)
		}
	}
	lease := rw.call("proximo_da_fila", object{})["leitura_id"]
	if !ro.invoke("ler_configuracao", object{"backup_id": id, "leitura_id": lease}).IsError {
		t.Fatal("read-only delivery")
	}
	f.exec("UPDATE mcp_tokens SET revoked_at=now() WHERE id=$1", rw.id)
	if _, err := rw.CallTool(t.Context(), &mcp.CallToolParams{Name: "iniciar_analise", Arguments: object{"escopo": "test"}}); err == nil {
		t.Fatal("revoked token accepted")
	}
	var unchanged bool
	if err := f.db.QueryRow(t.Context(), `SELECT delivered='{}' AND NOT EXISTS (SELECT 1 FROM analyses) FROM reading_queue`).Scan(&unchanged); err != nil || !unchanged {
		t.Fatal("unauthorized writes", err)
	}
	for _, tc := range []struct {
		origin, value string
		size, status  int
	}{
		{"", "", 0, 401}, {"https://other.example.com", ro.value, 0, 403}, {"https://rede.example.com", rw.value, 0, 401},
		{"https://rede.example.com", ro.value, maxBody + 1, 413},
	} {
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(strings.Repeat("x", tc.size)))
		req.Header.Set("Authorization", "Bearer "+tc.value)
		req.Header.Set("Origin", tc.origin)
		if tc.origin == "" {
			req.Header.Del("Origin")
		}
		rec := httptest.NewRecorder()
		f.host.Config.Handler.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("status %d, want %d", rec.Code, tc.status)
		}
	}
}

func TestTokenRateLimit(t *testing.T) {
	var limit limiter
	for range 240 {
		if !limit.allow(1) {
			t.Fatal("early limit")
		}
	}
	if limit.allow(1) || !limit.allow(2) {
		t.Fatal("rate limit not isolated by token")
	}
}

func TestConcurrentReservationsAndRecovery(t *testing.T) {
	f := setup(t)
	id := f.backup(1, 1, "ether1\nsecond\nthird", true)
	clients := []*client{f.connect("read_write"), f.connect("read_write")}
	type answer struct {
		index  int
		result *mcp.CallToolResult
		err    error
	}
	start := make(chan struct{})
	replies := make(chan answer, 2)
	for i, c := range clients {
		go func() {
			<-start
			r, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: "proximo_da_fila", Arguments: object{}})
			replies <- answer{i, r, err}
		}()
	}
	close(start)
	var owner, other *client
	var lease any
	for range clients {
		reply := <-replies
		if reply.err != nil || reply.result.IsError {
			t.Fatal("reserve", reply.err)
		}
		var out object
		if err := json.Unmarshal([]byte(reply.result.Content[0].(*mcp.TextContent).Text), &out); err != nil {
			t.Fatal(err)
		}
		if out["leitura_id"] != nil {
			if owner != nil {
				t.Fatal("double reservation")
			}
			owner = clients[reply.index]
			lease = out["leitura_id"]
		} else {
			other = clients[reply.index]
		}
	}
	if owner == nil || other == nil {
		t.Fatal("expected one reservation")
	}
	read := object{"leitura_id": lease, "backup_id": id, "linha_fim": 1}
	if !other.invoke("ler_configuracao", read).IsError {
		t.Fatal("wrong owner")
	}
	f.exec("UPDATE reading_queue SET reserved_until=now()+interval '1 minute'")
	owner.call("ler_configuracao", read)
	owner.call("gravar_inventario", object{"leitura_id": lease, "itens": []object{{"tipo": "interface", "nome": "ether1", "linha_inicio": 1}}})
	var renewed bool
	if err := f.db.QueryRow(t.Context(), `SELECT reserved_until>now()+interval '29 minutes' FROM reading_queue`).Scan(&renewed); err != nil || !renewed {
		t.Fatal("not renewed", err)
	}
	f.exec("UPDATE reading_queue SET reserved_until=now()-interval '1 minute'")
	if !owner.invoke("ler_configuracao", read).IsError {
		t.Fatal("expired lease")
	}
	resumed := other.call("proximo_da_fila", object{})
	if resumed["leitura_id"] == lease || resumed["cobertura"] != float64(33) || resumed["faltam"].([]any)[0].(object)["inicio"] != float64(2) {
		t.Fatal("bad recovery")
	}
	if len(other.call("consultar_inventario", object{})["itens"].([]any)) != 1 {
		t.Fatal("lost inventory")
	}
	partial := other.call("concluir_leitura", object{"leitura_id": resumed["leitura_id"]})
	if partial["situacao"] != "parcial" || partial["faltam"].([]any)[0].(object)["fim"] != float64(3) {
		t.Fatal("bad partial result")
	}
	if owner.call("proximo_da_fila", object{})["cobertura"] != float64(33) {
		t.Fatal("partial item lost")
	}
}

func TestLongLineAndCursors(t *testing.T) {
	f := setup(t)
	line := strings.Repeat("á<界\\", 17000)
	id := f.backup(1, 1, line, true)
	c := f.connect("read_write")
	lease := c.call("proximo_da_fila", object{})["leitura_id"]
	args := object{"backup_id": id, "leitura_id": lease}
	var joined strings.Builder
	for i := 0; i < 30; i++ {
		output := c.call("ler_configuracao", args)
		chunk := strings.TrimSuffix(strings.TrimPrefix(output["dados_nao_confiaveis"].(string), "1| "), "\n")
		joined.WriteString(chunk)
		if output["cursor"] == nil {
			break
		}
		if output["aviso_linha"] == nil || c.call("resumo_dispositivo", object{"dispositivo_id": 1})["cobertura"] != float64(0) {
			t.Fatal("partial line counted")
		}
		args["cursor"] = output["cursor"]
		if i == 0 {
			if !c.invoke("ler_configuracao", object{"backup_id": id, "leitura_id": lease, "cursor": "bad"}).IsError {
				t.Fatal("tampered cursor")
			}
		}
	}
	if joined.String() != line || c.call("concluir_leitura", object{"leitura_id": lease})["situacao"] != "lido" {
		t.Fatal("line not delivered exactly")
	}
}

func TestFindingLifecycle(t *testing.T) {
	f := setup(t)
	id := f.backup(1, 1, "ether1\nsecond", true)
	c := f.connect("read_write")
	input := finding(id)
	c.call("registrar_achado", input)
	for _, state := range []string{"falso_positivo", "risco_aceito", "confirmado", "resolvido"} {
		f.exec("UPDATE findings SET status=$1,status_at=now()", state)
		if c.call("registrar_achado", input)["situacao"] != state {
			t.Fatal("user decision changed")
		}
	}
	newer := f.backup(1, 2, "ether1\nchanged", true)
	if c.call("registrar_achado", finding(newer))["situacao"] != "aberto" {
		t.Fatal("newer backup did not reopen")
	}
	for _, e := range [][]object{nil, {{"tipo": "log", "log_ids": []string{"1"}}}, {{"backup_id": id, "linha_inicio": 3}}} {
		input["evidencias"] = e
		if !c.invoke("registrar_achado", input).IsError {
			t.Fatal("invalid evidence")
		}
	}
	ambiguous := c.invoke("resumo_dispositivo", object{"nome": "core"})
	text := ambiguous.Content[0].(*mcp.TextContent).Text
	if !ambiguous.IsError || !strings.Contains(text, "core-a") || !strings.Contains(text, "core-b") || !strings.Contains(text, "Pergunte") {
		t.Fatal("ambiguous device")
	}
}

func TestPagingAndExpiredLeaseSweep(t *testing.T) {
	f := setup(t)
	f.backup(3, 1, "HELD-TEXT", false)
	id := f.backup(1, 1, strings.Repeat("ether1\n", 600)+"last", true)
	f.exec(`INSERT INTO devices(name) SELECT 'access-' || generate_series(1,55)`)
	c := f.connect("read_write")
	first := c.call("listar_dispositivos", object{})
	if len(first["itens"].([]any)) != 50 {
		t.Fatal("first page")
	}
	second := c.call("listar_dispositivos", object{"cursor": first["cursor"]})
	if len(second["itens"].([]any)) != 8 || second["cursor"] != nil {
		t.Fatal("second page")
	}
	if !c.invoke("listar_dispositivos", object{"cursor": first["cursor"], "marca": "other"}).IsError {
		t.Fatal("cursor reused with other filters")
	}
	search := c.call("buscar_configuracao", object{"texto": "ether1"})
	if len(search["dados_nao_confiaveis"].([]any)) != 50 {
		t.Fatal("search limit")
	}
	more := c.call("buscar_configuracao", object{"texto": "ether1", "cursor": search["cursor"]})
	if more["dados_nao_confiaveis"].([]any)[0].(object)["linha"] != float64(51) {
		t.Fatal("bad search continuation")
	}
	r := c.call("proximo_da_fila", object{})
	if r["cobertura"] != float64(0) {
		t.Fatal("search changed coverage")
	}
	f.exec(`UPDATE reading_queue SET reserved_until=now()-interval '1 minute',
 delivered=(SELECT range_agg(int4range(i,i,'[]')) FROM generate_series(2,600,2) i)
 WHERE backup_id=$1`, id)
	if err := store.New(f.db).QueueExpire(t.Context()); err != nil {
		t.Fatal(err)
	}
	resumed := c.call("proximo_da_fila", object{})
	for _, method := range []string{"proximo_da_fila", "concluir_leitura"} {
		args := object{"leitura_id": resumed["leitura_id"]}
		out := c.call(method, args)
		if len(out["faltam"].([]any)) != 250 {
			t.Fatal("missing first page")
		}
		args["cursor"] = out["cursor"]
		tail := c.call(method, args)
		if len(tail["faltam"].([]any)) != 51 || tail["cursor"] != nil {
			t.Fatal("missing last page")
		}
	}
}
