//nolint:misspell // Portuguese API names and fixtures.
package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"mimic/internal/network/diagnostics"
)

func TestCaseFromProblemToConclusion(t *testing.T) {
	f := setup(t)
	f.exec(`INSERT INTO public.nodes(id,name) VALUES (71,'a')`)
	f.exec(`UPDATE devices SET node_id=71 WHERE id=1`)
	old := f.backup(1, 1, "/ip firewall nat\nadd action=masquerade out-interface=ether1", true)
	current := f.backup(1, 2, "/ip firewall nat\nadd action=masquerade out-interface=ether2", true)
	other := f.backup(2, 1, "x", true)
	visits := 0
	f.answer = func(context.Context, int64, diagnostics.Request) ([]diagnostics.Answer, error) {
		visits++
		return []diagnostics.Answer{{Kind: "ping", Lines: []string{"ANSWER-TEXT"}}, {Kind: "bgp", Error: "recusado"}}, nil
	}
	c := f.connect("read_write")
	opened := c.call("abrir_caso", object{"problema": "Clientes sem internet", "desde": "01:10", "dispositivo_ids": []int{1, 1}})
	id := opened["caso_id"]
	if len(opened["casos_anteriores"].([]any)) != 0 {
		t.Error("the new case is not a previous one")
	}
	visit := object{"caso_id": id, "dispositivo_id": 1, "consultas": []string{"ping", "bgp"}, "ip": "192.0.2.9"}
	answers := c.call("diagnosticar_equipamento", visit)["respostas"].([]any)
	good, failed := answers[0].(object)["consulta_id"], answers[1].(object)["consulta_id"]

	conclusion := func(change object) object {
		in := object{"caso_id": id, "causa": "NAT na porta errada", "explicacao": "A rota sai por ether1.", "confianca": "alta",
			"consultas":         []object{{"consulta_id": good, "resultado": "5 de 5 respostas"}},
			"evidencias":        []object{{"backup_id": current, "base_backup_id": old}, {"backup_id": current, "linha_inicio": 2}},
			"comandos_correcao": "set out-interface=ether1", "comandos_desfazer": "set out-interface=ether2"}
		for k, v := range change {
			in[k] = v
		}
		return in
	}
	for name, change := range map[string]object{
		"no evidence":          {"consultas": []object{}, "evidencias": []object{}},
		"invented query":       {"consultas": []object{{"consulta_id": 999, "resultado": "x"}}},
		"query without answer": {"consultas": []object{{"consulta_id": failed, "resultado": "x"}}},
		"line that is not":     {"evidencias": []object{{"backup_id": current, "linha_inicio": 9}}},
		"other device":         {"evidencias": []object{{"backup_id": current, "base_backup_id": other}}},
		"versions swapped":     {"evidencias": []object{{"backup_id": old, "base_backup_id": current}}},
		"no way back":          {"comandos_desfazer": ""},
		"no cause":             {"causa": " "},
		"long":                 {"explicacao": strings.Repeat("x", 12001)},
		"other case":           {"caso_id": 99},
	} {
		if !c.invoke("concluir_caso", conclusion(change)).IsError {
			t.Error("accepted", name)
		}
	}
	var evidences int
	if err := f.db.QueryRow(t.Context(), `SELECT count(*) FROM case_evidences`).Scan(&evidences); err != nil || evidences != 0 {
		t.Error("a refused conclusion left evidence", evidences, err)
	}
	c.call("concluir_caso", conclusion(nil))
	c.call("concluir_caso", conclusion(object{"causa": "NAT em ether2"})) // replaces

	got := c.call("ler_caso", object{"caso_id": id})
	raw, _ := json.Marshal(got)
	if got["situacao"] != "aguardando" || got["causa"] != "NAT em ether2" || len(got["evidencias"].([]any)) != 2 || len(got["consultas"].([]any)) != 2 ||
		!strings.Contains(string(raw), "192.0.2.9") || strings.Contains(string(raw), "ANSWER-TEXT") {
		t.Errorf("%s", raw)
	}
	if n := len(c.call("listar_casos", object{"texto": "INTERNET", "dispositivo_id": 1, "situacao": "aguardando"})["itens"].([]any)); n != 1 {
		t.Error("list", n)
	}
	if n := len(c.call("abrir_caso", object{"problema": "De novo", "dispositivo_ids": []int{1}})["casos_anteriores"].([]any)); n != 1 {
		t.Error("previous cases", n)
	}

	ro := f.connect("read")
	if !ro.invoke("abrir_caso", object{"problema": "x", "dispositivo_ids": []int{1}}).IsError || !ro.invoke("concluir_caso", conclusion(nil)).IsError {
		t.Error("read token wrote")
	}

	// Once a person closes it, the AI can only read it. The device is not visited either.
	visits = 0
	f.exec(`UPDATE cases SET status='descartado',status_note='Era o cabo' WHERE id=1`)
	if !c.invoke("concluir_caso", conclusion(nil)).IsError || !c.invoke("diagnosticar_equipamento", visit).IsError || visits != 0 {
		t.Error("changed a closed case", visits)
	}
	if got := c.call("ler_caso", object{"caso_id": id}); got["observacao_da_pessoa"] != "Era o cabo" {
		t.Error("the AI must see why it was wrong")
	}

	f.exec(`UPDATE devices SET ai_visible=false WHERE id=1`)
	if n := len(c.call("listar_casos", object{})["itens"].([]any)); n != 0 {
		t.Error("case of a hidden device", n)
	}
	for tool, in := range map[string]object{"ler_caso": {"caso_id": id}, "concluir_caso": conclusion(nil), "abrir_caso": {"problema": "x", "dispositivo_ids": []int{1}}} {
		if !c.invoke(tool, in).IsError {
			t.Error(tool, "reached a hidden device")
		}
	}
}
