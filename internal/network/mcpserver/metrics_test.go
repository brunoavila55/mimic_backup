package mcpserver

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mimic/internal/network/diagnostics"
	"mimic/internal/services/zabbix/zabbixtest"
	"mimic/pkg/crypto"
)

type hideOnly struct{ Reader }

func (hideOnly) HideEach(_ context.Context, texts []string) error {
	for i := range texts {
		texts[i] = strings.ReplaceAll(texts[i], "Segr3do", "[oculto]")
	}
	return nil
}

func TestMeasures(t *testing.T) {
	f := setup(t)
	f.device = hideOnly{&diagnostics.Service{}}
	f.backup(1, 1, "a", true)
	c := f.connect("read")
	text := func(r *mcp.CallToolResult) string { return r.Content[0].(*mcp.TextContent).Text }
	if r := c.invoke("consultar_medicoes", object{"dispositivo_id": 1}); !r.IsError || !strings.Contains(text(r), "ligar o monitoramento") {
		t.Error(text(r))
	}
	f.exec(`SELECT prepare_samples(now());
		INSERT INTO snmp_accesses(name,secrets_encrypted) VALUES ('x','x'); INSERT INTO device_metrics(device_id,access_id,about,read_at) VALUES (1,1,'RouterOS',now());
		INSERT INTO device_ports(device_id,name,position,alias,speed_mbps,up,in_bps,out_bps,read_at) VALUES (1,'ether1',1,'senha Segr3do',1000,true,12000000,3000000,now());
		INSERT INTO metric_series(device_id,kind,instance,value,read_at) VALUES (1,'entrada','ether1',12000000,now()),(1,'temperatura','cpu',47.123,now());
		INSERT INTO samples_minute VALUES (1,now(),12000000),(1,now()-interval '1 minute',4000000),(2,now(),47.123)`)
	r := c.invoke("consultar_medicoes", object{"dispositivo_id": 1})
	if s := text(r); r.IsError || strings.Contains(s, "Segr3do") || !strings.Contains(s, `"entrada_mbps":12`) || !strings.Contains(s, `"valor":47.12`) {
		t.Error(s)
	}
	if p := c.call("consultar_medicoes", object{"dispositivo_id": 1, "porta": "ETHER1", "horas": 6}); p["entrada"].(object)["maior"] != 12.0 || p["entrada"].(object)["menor"] != 4.0 {
		t.Error(p)
	}
	if p := c.call("consultar_medicoes", object{"dispositivo_id": 1, "sensor": "temperatura"}); p["unidade"] != "°C" || len(p["partes"].([]any)) != 1 {
		t.Error(p)
	}
	for _, bad := range []object{{"dispositivo_id": 1, "porta": "x"}, {"dispositivo_id": 1, "sensor": "cpu"}, {"dispositivo_id": 1, "horas": 5}, {"dispositivo_id": 1, "porta": "ether1", "sensor": "cpu"}} {
		if !c.invoke("consultar_medicoes", bad).IsError {
			t.Error("accepted", bad)
		}
	}

	// The same questions about a device that Mimic reads from a Zabbix.
	now := time.Now().Unix()
	item := func(id, name, units string) zabbixtest.Item {
		return zabbixtest.Item{ID: id, Name: name, Key: "x", Units: units, Type: "0", Value: "7", Clock: now, History: func(int64) [][2]float64 { return [][2]float64{{float64(now - 60), 2000000}, {float64(now), 4000000}} }}
	}
	z := httptest.NewServer(&zabbixtest.Server{Version: "7.0.1", Token: "certo", Hosts: []zabbixtest.Host{{ID: "9", Items: []zabbixtest.Item{item("1", "Entrada", "bps"), item("2", "BGP Segr3do rotas", ""), item("3", "BGP vizinhos", "")}}}})
	defer z.Close()
	t.Setenv("SECRET_KEY", "0123456789abcdef0123456789abcdef")
	sealed, err := crypto.Encrypt("certo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(t.Context(), `INSERT INTO zabbix_servers(name,url,token_encrypted) VALUES ('z',$1,$2)`, z.URL+"/api_jsonrpc.php", sealed); err != nil {
		t.Fatal(err)
	}
	if !c.invoke("consultar_medicoes", object{"dispositivo_id": 1, "item": "bgp"}).IsError {
		t.Error("items without Zabbix")
	}
	f.exec(`UPDATE device_metrics SET access_id=NULL, zabbix_id=1, zabbix_host='9' WHERE device_id=1; UPDATE metric_series SET item='1' WHERE kind='entrada'`)
	if p := c.call("consultar_medicoes", object{"dispositivo_id": 1, "porta": "ether1", "horas": 1}); p["origem"] != "zabbix" || p["erros_24h"] != nil || p["entrada"].(object)["maior"] != 4.0 {
		t.Error(p)
	}
	if r := c.invoke("consultar_medicoes", object{"dispositivo_id": 1, "item": "bgp"}); r.IsError || strings.Contains(text(r), "Segr3do") || !strings.Contains(text(r), "BGP vizinhos") {
		t.Error(text(r))
	}
	if p := c.call("consultar_medicoes", object{"dispositivo_id": 1, "item": "vizinhos"}); p["agora"] != "7" || p["historico"].(object)["maior"] != 4000000.0 {
		t.Error(p)
	}
	z.Close()
	if r := c.invoke("consultar_medicoes", object{"dispositivo_id": 1, "porta": "ether1"}); !r.IsError || !strings.Contains(text(r), "O Zabbix não respondeu") {
		t.Error(text(r))
	}

	f.exec(`UPDATE devices SET ai_visible=false WHERE id=1`)
	if !c.invoke("consultar_medicoes", object{"dispositivo_id": 1}).IsError {
		t.Error("showed a hidden device")
	}
}
