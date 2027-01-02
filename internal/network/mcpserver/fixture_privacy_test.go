//nolint:misspell // Portuguese MCP tool names.
package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mimic/internal/network/backup"
	"mimic/internal/network/diagnostics"
)

// Exercise the actual upload and release boundary, not pre-masked database rows.
func TestFixturePrivacyAcrossMCPTools(t *testing.T) {
	files, err := filepath.Glob("../testdata/*/*.txt")
	if err != nil || len(files) < 7 {
		t.Fatalf("expected synthetic exports, got %d: %v", len(files), err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			f := setup(t)
			// The unrelated sentinel device is visible until it has a held backup.
			f.exec("DELETE FROM devices WHERE id = 3")
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			manifest, err := os.ReadFile(strings.TrimSuffix(file, ".txt") + ".secrets.json")
			if err != nil {
				t.Fatal(err)
			}
			var want struct {
				Secrets []string `json:"secrets"`
			}
			if err := json.Unmarshal(manifest, &want); err != nil || len(want.Secrets) == 0 {
				t.Fatal("invalid secret manifest", err)
			}
			svc := backup.New(f.db, make([]byte, 32), []byte("test"), 1<<20)
			deviceID := int64(1)
			base := f.backup(1, 1, "interface ether1 mtu=1492", true)
			upload, err := svc.Upload(t.Context(), 1, filepath.Base(file), raw, &deviceID)
			if err != nil {
				t.Fatal(err)
			}
			id := upload.Backup.ID
			c := f.connect("read_write")
			if upload.Backup.Released || !c.invoke("ler_configuracao", object{"backup_id": id}).IsError {
				t.Fatal("first export visible before review")
			}
			if _, err := svc.Release(t.Context(), 1, id); err != nil {
				t.Fatal(err)
			}

			exercised := map[string]bool{}
			call := func(name string, args object) object {
				t.Helper()
				exercised[name] = true
				for page := 0; page < 100; page++ {
					reply := c.call(name, args)
					// Inspect decoded strings as JSON escaping can hide punctuation in secrets.
					var inspect func(any)
					inspect = func(v any) {
						switch value := v.(type) {
						case string:
							for i, secret := range want.Secrets {
								if strings.Contains(value, secret) {
									t.Fatalf("%s exposed fixture secret #%d", name, i+1)
								}
							}
						case map[string]any:
							for key, item := range value {
								inspect(key)
								inspect(item)
							}
						case []any:
							for _, item := range value {
								inspect(item)
							}
						}
					}
					inspect(reply)
					cursor, _ := reply["cursor"].(string)
					if cursor == "" {
						return reply
					}
					args["cursor"] = cursor
				}
				t.Fatalf("%s did not terminate pagination", name)
				return nil
			}
			call("listar_dispositivos", object{})
			call("resumo_dispositivo", object{"dispositivo_id": 1})
			call("situacao_da_fila", object{})
			lease := call("proximo_da_fila", object{})["leitura_id"]
			if lease == nil {
				t.Fatal("missing reservation")
			}
			call("ler_configuracao", object{"leitura_id": lease, "backup_id": id})
			call("buscar_configuracao", object{"texto": ".*", "regex": true})
			call("comparar_backups", object{"base_backup_id": base, "backup_id": id})
			call("gravar_inventario", object{"leitura_id": lease, "itens": []object{{"tipo": "interface", "nome": "unverified", "linha_inicio": 1}}})
			call("consultar_inventario", object{})
			call("registrar_ligacao", object{"dispositivo_a_id": 1, "dispositivo_b_id": 2})
			call("registrar_caminho", object{"nome": "principal", "tipo": "principal", "dispositivo_ids": []int64{1, 2}})
			call("listar_caminhos", object{})
			call("mapear_vizinhanca", object{})
			call("consultar_portas", object{"texto": "e"})
			call("enderecos_livres", object{})
			// Not every fixture has a subnet on a port. A refusal must not show a secret either.
			exercised["nomear_sub_rede"] = true
			named, err := json.Marshal(c.invoke("nomear_sub_rede", object{"rede": "192.0.2.0/30", "nome": "Enlace"}))
			if err != nil {
				t.Fatal(err)
			}
			for i, secret := range want.Secrets {
				if strings.Contains(string(named), secret) {
					t.Fatalf("nomear_sub_rede exposed fixture secret #%d", i+1)
				}
			}
			// The worst answer of a device would be its own configuration.
			f.exec(`INSERT INTO public.nodes(id,name) VALUES (71,'a')`)
			f.exec(`UPDATE devices SET node_id=71 WHERE id=1`)
			f.answer = diagnostics.New(svc, diagnostics.Device{Collect: func(context.Context, int64, []string, string, string) ([]diagnostics.Result, error) {
				return []diagnostics.Result{{Kind: "interfaces", Text: string(raw)}}, nil
			}}).Run
			f.exec(`UPDATE devices SET live_query=true WHERE id=1`)
			f.device = diagnostics.New(svc, diagnostics.Device{
				Check: func(_ context.Context, _ int64, commands []string) ([]string, error) { return commands, nil },
				Query: func(context.Context, int64, []string) ([]diagnostics.Result, error) {
					return []diagnostics.Result{{Kind: "x", Text: string(raw)}, {Kind: "x", Error: string(raw)}}, nil
				}})
			opened := call("abrir_caso", object{"problema": "Sem internet", "dispositivo_ids": []int{1}})["caso_id"]
			if r := call("diagnosticar_equipamento", object{"caso_id": opened, "dispositivo_id": 1, "consultas": []string{"interfaces"}}); len(r["respostas"].([]any)[0].(object)["linhas"].([]any)) == 0 {
				t.Fatal("empty diagnosis")
			}
			call("consultar_equipamento", object{"caso_id": opened, "dispositivo_id": 1, "comandos": []string{"/interface print"}})
			// The worst comment of a port would be a line of the configuration, when the line says by itself that it has a secret.
			f.exec(`INSERT INTO snmp_accesses(name,secrets_encrypted) VALUES ('x','x'); INSERT INTO device_metrics(device_id,access_id) VALUES (1,1)`)
			f.exec(`INSERT INTO device_ports(device_id,name,position,alias,up,read_at) SELECT 1,'p'||n,n,line,true,now() FROM unnest($1::text[]) WITH ORDINALITY AS t(line,n) WHERE line ~ '^[^ ]' AND line !~ 'read-access=' ORDER BY line ~* 'pass|secret|key|community' DESC LIMIT 80`, strings.Split(string(raw), "\n"))
			if len(call("consultar_medicoes", object{"dispositivo_id": 1})["portas"].([]any)) == 0 {
				t.Fatal("no ports")
			}
			call("concluir_caso", object{"caso_id": opened, "causa": "x", "explicacao": "x", "confianca": "alta", "evidencias": []object{{"backup_id": id, "linha_inicio": 1}}})
			call("ler_caso", object{"caso_id": opened})
			call("listar_casos", object{})
			analysis := call("iniciar_analise", object{"escopo": "rede"})["analise_id"]
			input := finding(id)
			input["analise_id"] = analysis
			call("registrar_achado", input)
			call("listar_achados", object{})
			call("finalizar_analise", object{"analise_id": analysis, "resumo": "ok", "nao_verificado": "logs"})
			if call("concluir_leitura", object{"leitura_id": lease})["situacao"] != "lido" {
				t.Fatal("incomplete read")
			}
			tools, err := c.ListTools(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, tool := range tools.Tools {
				if !exercised[tool.Name] {
					t.Errorf("no privacy scenario for %s", tool.Name)
				}
			}
		})
	}
}

// A value masked after the reading must also leave what was recorded from it.
func TestMaskScrubsRecordedText(t *testing.T) {
	f := setup(t)
	const hidden = `Zq"7\frase-nova`
	raw := []byte("interface ether1\ndescription " + hidden + "\nmtu 1500\n")
	deviceID := int64(1)
	svc := backup.New(f.db, make([]byte, 32), []byte("test"), 1<<20)
	up, err := svc.Upload(t.Context(), 1, "a.txt", raw, &deviceID)
	if err != nil {
		t.Fatal(err)
	}
	id := up.Backup.ID
	if _, err := svc.Release(t.Context(), 1, id); err != nil {
		t.Fatal(err)
	}
	c := f.connect("read_write")
	lease := c.call("proximo_da_fila", object{})["leitura_id"]
	args := object{"leitura_id": lease, "backup_id": id}
	for {
		cursor, _ := c.call("ler_configuracao", args)["cursor"].(string)
		if cursor == "" {
			break
		}
		args["cursor"] = cursor
	}
	saved := c.call("gravar_inventario", object{"leitura_id": lease, "itens": []object{{
		"tipo": "interface", "nome": "ether1", "linha_inicio": 1, "linha_fim": 3, "atributos": object{"descricao": hidden},
	}}})
	if saved["gravados"] != float64(1) {
		t.Fatal("inventory refused", saved)
	}
	in := finding(id)
	in["descricao"] = "contém " + hidden
	c.call("registrar_achado", in)
	kase := c.call("abrir_caso", object{"problema": "contém " + hidden, "dispositivo_ids": []int{1}})["caso_id"]
	c.call("concluir_caso", object{"caso_id": kase, "causa": hidden, "explicacao": "x", "confianca": "alta", "evidencias": []object{{"backup_id": id, "linha_inicio": 1, "observacao": hidden}}})

	before, _ := json.Marshal([]object{c.call("consultar_inventario", object{}), c.call("listar_achados", object{}), c.call("ler_caso", object{"caso_id": kase})})
	if strings.Count(string(before), "frase-nova") != 5 {
		t.Fatalf("value not recorded: %s", before)
	}
	start := len("description ")
	if _, err := svc.Mask(t.Context(), 1, id, backup.Selection{Line: 2, Start: start, End: start + len(hidden)}); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal([]object{c.call("consultar_inventario", object{}), c.call("listar_achados", object{}), c.call("ler_caso", object{"caso_id": kase})})
	if strings.Contains(string(after), "frase-nova") || strings.Count(string(after), "[SEGREDO:regra:") != 5 {
		t.Fatalf("recorded value survived masking: %s", after)
	}
}
