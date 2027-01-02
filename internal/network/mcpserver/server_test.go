//nolint:misspell // Portuguese API names and fixtures.
package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mimic/internal/network/audit"
	"mimic/internal/network/auth"
	"mimic/internal/network/diagnostics"
	"mimic/internal/network/queue"
	"mimic/internal/network/store"
	"mimic/internal/network/testdb"
	"mimic/internal/network/topology"
	"mimic/internal/services/zabbix"
)

type fixture struct {
	t       *testing.T
	db      *pgxpool.Pool
	service *auth.Service
	host    *httptest.Server
	answer  func(context.Context, int64, diagnostics.Request) ([]diagnostics.Answer, error)
	device  Reader // for free queries
}

func setup(t *testing.T) *fixture {
	t.Helper()
	db := testdb.New(t)
	f := &fixture{t: t, db: db, service: auth.NewService(db, []byte("synthetic-test"))}
	f.exec(`INSERT INTO public.users(username) VALUES ('ana');
 INSERT INTO devices(name,role) VALUES ('core-a','core'),('core-b','borda'),('HELD-HOST','outro')`)
	f.host = httptest.NewServer(New(db, f.service, "https://rede.example.com", fakeReader{f}, zabbix.New()))
	t.Cleanup(f.host.Close)
	return f
}

// fakeReader answers what each test decides.
type fakeReader struct{ f *fixture }

func (r fakeReader) Run(ctx context.Context, id int64, in diagnostics.Request) ([]diagnostics.Answer, error) {
	return r.f.answer(ctx, id, in)
}
func (r fakeReader) Check(ctx context.Context, id int64, commands []string) ([]string, error) {
	return r.f.device.Check(ctx, id, commands)
}
func (r fakeReader) Query(ctx context.Context, id int64, commands []string) ([]diagnostics.Answer, error) {
	return r.f.device.Query(ctx, id, commands)
}
func (r fakeReader) Hide(ctx context.Context, text string) (string, error) {
	return r.f.device.Hide(ctx, text)
}

func (r fakeReader) HideEach(ctx context.Context, texts []string) error {
	return r.f.device.HideEach(ctx, texts)
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}
func (f *fixture) backup(device, version int, text string, released bool) int64 {
	f.t.Helper()
	ctx := f.t.Context()
	var id int64
	err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO backups(device_id,version,uploaded_by,filename,hostname,sha256,original_encrypted,masked_text,line_count,mcp_liberado)
 VALUES ($1,$2,1,'test','HELD-HOST','-','ORIGINAL-SECRET',$3,$4,$5) RETURNING id`, device, version, text, strings.Count(text, "\n")+1, released).Scan(&id)
		if err != nil || !released {
			return err
		}
		return queue.Enqueue(ctx, store.New(tx), id)
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(req)
}

type client struct {
	*mcp.ClientSession
	t     *testing.T
	id    int64
	value string
}

func (f *fixture) connect(scope string) *client {
	f.t.Helper()
	ctx := f.t.Context()
	tok, v, err := f.service.CreateMCPToken(ctx, 1, "test", scope)
	if err != nil {
		f.t.Fatal(err)
	}
	cl := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := cl.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: f.host.URL, HTTPClient: &http.Client{Transport: bearer(v)}, MaxRetries: -1}, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { _ = cs.Close() })
	return &client{cs, f.t, tok.ID, v}
}
func (c *client) invoke(name string, args object) *mcp.CallToolResult {
	c.t.Helper()
	r, err := c.CallTool(c.t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		c.t.Fatalf("%s: %v", name, err)
	}
	checkSafe(c.t, r)
	return r
}
func checkSafe(t *testing.T, r any) {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"HELD-HOST", "HELD-TEXT", "ORIGINAL-SECRET"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("unreleased or original data in response")
		}
	}
}
func (c *client) call(name string, args object) object {
	c.t.Helper()
	r := c.invoke(name, args)
	text := r.Content[0].(*mcp.TextContent).Text
	if r.IsError {
		c.t.Fatalf("%s: %s", name, text)
	}
	if len(text) > maxReply {
		c.t.Fatalf("oversized reply from %s", name)
	}
	var out object
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		c.t.Fatal(err)
	}
	return out
}
func finding(id int64) object {
	return object{"chave": "ether1-mtu", "categoria": "MTU", "titulo": "Revisar MTU", "descricao": "Verificar enlace",
		"impacto": "Pode causar fragmentação", "confianca": "alta", "severidade": "media",
		"comandos_correcao": "interface ethernet set ether1 mtu=1500", "comandos_desfazer": "interface ethernet set ether1 mtu=1492",
		"evidencias": []object{{"backup_id": id, "linha_inicio": 1}}}
}
func TestFlow(t *testing.T) {
	f := setup(t)
	id := f.backup(1, 1, "interface ether1 mtu=1492\nip address 192.0.2.1 255.255.255.252\nvlan 10 to 20", true)
	c := f.connect("read_write")
	r := c.call("proximo_da_fila", object{})
	lease := r["leitura_id"]
	if lease == nil || r["cobertura"] != float64(0) {
		t.Fatal("missing lease")
	}
	c.call("buscar_configuracao", object{"texto": "ether[0-9]", "regex": true})
	in := object{"leitura_id": lease, "backup_id": id, "linha_fim": 2}
	first := c.call("ler_configuracao", in)
	if !strings.Contains(first["dados_nao_confiaveis"].(string), "1| interface ether1") {
		t.Fatal("missing line numbers")
	}
	items := object{"leitura_id": lease, "itens": []object{
		{"tipo": "interface", "nome": "ether1", "linha_inicio": 1, "padrao_presumido": object{"vlan": 88}},
		{"tipo": "ip", "nome": "192.0.2.1/30", "linha_inicio": 2},
		{"tipo": "vlan", "nome": "15", "linha_inicio": 3},
		{"tipo": "vlan", "nome": "20", "linha_inicio": 4},
		{"tipo": "interface", "nome": "ether9", "linha_inicio": 1},
		{"tipo": "interface", "nome": "ether1", "linha_inicio": 1, "atributos": object{"ip": "192.0.2.10"}},
		{"tipo": "interface", "nome": "ether1", "linha_inicio": 1, "atributos": object{"vlan_id": 999}},
		{"tipo": "ip", "nome": "192.0.2.1/30", "linha_inicio": 2, "atributos": object{"interface": "ether9"}},
	}}
	for range 2 {
		out := c.call("gravar_inventario", items)
		if out["gravados"] != float64(2) || len(out["recusados"].([]any)) != 6 {
			t.Fatal("item validation failed")
		}
	}
	if got := c.call("consultar_inventario", object{}); len(got["itens"].([]any)) != 2 {
		t.Fatal("duplicate inventory")
	}
	a := c.call("iniciar_analise", object{"escopo": "principal"})
	input := finding(id)
	input["analise_id"] = a["analise_id"]
	fid := c.call("registrar_achado", input)["achado_id"]
	input["categoria"] = " mtu "
	if c.call("registrar_achado", input)["achado_id"] != fid {
		t.Fatal("duplicate finding")
	}
	c.call("finalizar_analise", object{"analise_id": a["analise_id"], "resumo": "ok", "nao_verificado": "logs"})
	if got := c.call("listar_achados", object{}); len(got["itens"].([]any)) != 1 {
		t.Fatal("missing finding")
	}
	var verified bool
	if err := f.db.QueryRow(t.Context(), `SELECT fix_commands<>'' AND undo_commands<>'' AND
 (SELECT count(*) FROM finding_evidences)=1 FROM findings`).Scan(&verified); err != nil || !verified {
		t.Fatal(err)
	}
	c.call("ler_configuracao", object{"leitura_id": lease, "backup_id": id, "linha_inicio": 3})
	c.call("gravar_inventario", object{"leitura_id": lease, "itens": []object{{"tipo": "vlan", "nome": "15", "linha_inicio": 3}}})
	if c.call("concluir_leitura", object{"leitura_id": lease})["situacao"] != "lido" {
		t.Fatal("incomplete")
	}
	newID := f.backup(1, 2, "header\ninterface ether1 mtu=1492\nchanged\nvlan 10 to 20", true)
	next := c.call("proximo_da_fila", object{})
	if next["base_backup_id"] != float64(id) || next["cobertura"] != float64(50) {
		t.Fatal("bad carry")
	}
	saved := c.call("consultar_inventario", object{})["itens"].([]any)
	if len(saved) != 2 || saved[0].(object)["linha_inicio"] != float64(2) || saved[1].(object)["linha_inicio"] != float64(4) {
		t.Fatal("bad evidence remap")
	}
	c.call("comparar_backups", object{"base_backup_id": id, "backup_id": newID})
	if err := f.db.QueryRow(t.Context(), `SELECT count(*)>=15 AND bool_and(detail::text NOT LIKE '%ether1%')
 FROM audit_log WHERE token_id=$1`, c.id).Scan(&verified); err != nil || !verified {
		t.Fatal("audit check failed", err)
	}
}

func TestTopologyFlow(t *testing.T) {
	f := setup(t)
	if _, err := topology.New(f.db).CreatePath(t.Context(), audit.Actor{UserID: 1}, topology.PathInput{Name: "test", Kind: "reserva", DeviceIDs: []int64{1, 2}}); err != nil {
		t.Fatal(err)
	}
	c := f.connect("read_write")
	a := object{"dispositivo_a_id": 1, "dispositivo_b_id": 2, "interface_a": "ether1", "informada_pelo_usuario_na_conversa": true}
	link := c.call("registrar_ligacao", a)
	if link["situacao"] != "confirmada" {
		t.Fatal("not confirmed")
	}
	b := object{"dispositivo_a_id": 2, "dispositivo_b_id": 1, "interface_b": "ether1", "interface_a": "ether2"}
	if c.call("registrar_ligacao", b)["ligacao_id"] != link["ligacao_id"] {
		t.Fatal("duplicate")
	}
	neighbors := c.call("mapear_vizinhanca", object{"dispositivo_id": 1})["confirmadas"].([]any)
	if len(neighbors) != 1 || neighbors[0].(object)["interface_b"] != "ether2" {
		t.Fatal("failed to complete empty fields")
	}
	suggested := c.call("registrar_ligacao", object{"dispositivo_a_id": 1, "dispositivo_b_id": 2, "interface_a": "sfp1"})
	if suggested["situacao"] != "sugerida" {
		t.Fatal("inferred link promoted")
	}
	a["ligacao_id"] = link["ligacao_id"]
	a["interface_a"] = "ether9"
	if !c.invoke("registrar_ligacao", a).IsError {
		t.Fatal("changed confirmed interface")
	}
	c.call("registrar_caminho", object{"nome": "principal", "tipo": "principal", "dispositivo_ids": []int64{1, 2}})
	if len(c.call("listar_caminhos", object{})["itens"].([]any)) != 2 {
		t.Fatal("missing path")
	}
}

func TestFindingWithSeveralRanges(t *testing.T) {
	f := setup(t)
	a := f.backup(1, 1, "interface ether1\nmtu 1500\ndescription a", true)
	b := f.backup(2, 1, "interface ether1\nmtu 1400", true)
	c := f.connect("read_write")
	in := finding(a)
	in["evidencias"] = []object{
		{"backup_id": b, "linha_inicio": 2},
		{"backup_id": a, "linha_inicio": 1},
		{"backup_id": a, "linha_inicio": 2, "linha_fim": 3},
	}
	first := c.call("registrar_achado", in)
	// The order of the evidence does not make it another finding.
	in["evidencias"] = []object{{"backup_id": a, "linha_inicio": 1}, {"backup_id": b, "linha_inicio": 2}}
	if again := c.call("registrar_achado", in); again["achado_id"] != first["achado_id"] {
		t.Fatal("duplicate finding", first, again)
	}
	var devices, evidences int
	if err := f.db.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM finding_devices), (SELECT count(*) FROM finding_evidences)`).Scan(&devices, &evidences); err != nil {
		t.Fatal(err)
	}
	if devices != 2 || evidences != 3 {
		t.Fatalf("devices=%d evidences=%d", devices, evidences)
	}
}
