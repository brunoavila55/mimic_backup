package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"mimic/internal/access"
)

func TestSearchConfig(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	core := addConfig(t, s, "CORE-01", true, "/ip address\nadd address=192.0.2.14/24 interface=ether8\n/ip route\nadd gateway=192.0.2.14")
	addConfig(t, s, "POP-01", false, "/ip dns\nset servers=198.51.100.1 comment=\""+strings.Repeat("x", 900)+" ACHEI\"")
	c.user.Role = access.RoleViewer

	search := func(q string) (v struct {
		Items   []configHitJSON
		Devices int
	}) {
		t.Helper()
		if err := json.Unmarshal([]byte(c.want(200, "GET", "/api/search/config?q="+q, "")), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := search("192.0.2.14")
	if len(v.Items) != 1 || v.Items[0].Device.ID != core || v.Items[0].Total != 2 || v.Items[0].Lines[0].Number != 2 || v.Items[0].Lines[1].Number != 4 {
		t.Fatalf("%+v", v)
	}
	if v := search("achei"); len(v.Items) != 1 || !strings.Contains(v.Items[0].Lines[0].Text, "ACHEI") || len(v.Items[0].Lines[0].Text) > 310 {
		t.Fatalf("long line: %+v", v)
	}
	if v := search("%25%25%25"); len(v.Items) != 0 {
		t.Fatal("wildcard was not escaped")
	}
	c.want(422, "GET", "/api/search/config?q=ab", "")
}
