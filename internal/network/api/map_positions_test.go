package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestMapPositionsAndBulkSite(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	expect := func(method, path, body string, code int) []byte {
		t.Helper()
		res := c.do(method, path, body)
		if res.Code != code {
			t.Fatalf("%s %s %s: got %d, want %d: %s", method, path, body, res.Code, code, res.Body)
		}
		return res.Body.Bytes()
	}
	getMap := func() (m mapJSON) {
		t.Helper()
		mustDecodeJSON(t, expect("GET", "/api/map", "", 200), &m)
		return m
	}
	ids := make([]int64, 3)
	for i := range ids {
		var d deviceJSON
		mustDecodeJSON(t, expect("POST", "/api/devices", fmt.Sprintf(`{"name":"sw-%d","role":"switch"}`, i), http.StatusCreated), &d)
		ids[i] = d.ID
	}
	if body := string(expect("GET", "/api/map", "", 200)); !strings.Contains(body, `"positions":[]`) {
		t.Fatalf("positions must be [] and never null: %s", body)
	}

	pos := func(id int64) string { return fmt.Sprintf("/api/map/positions/%d", id) }
	expect("PUT", pos(ids[0]), `{"x":10,"y":-20}`, 204)
	expect("PUT", pos(ids[0]), `{"x":0,"y":-24}`, 204)
	expect("PUT", pos(ids[1]), `{"x":8,"y":8}`, 204)
	expect("PUT", pos(ids[1]), `{"x":8}`, 422)
	expect("PUT", pos(ids[1]), `{"x":20001,"y":0}`, 422)
	expect("PUT", pos(ids[1]), `{"x":0,"y":-20001}`, 422)
	expect("PUT", pos(999999), `{"x":0,"y":0}`, 404)
	if p := getMap().Positions; len(p) != 2 || p[0] != (positionJSON{DeviceID: ids[0], X: 0, Y: -24}) {
		t.Fatalf("positions: %+v", p)
	}
	expect("DELETE", pos(ids[0]), "", 204)
	if p := getMap().Positions; len(p) != 1 || p[0].DeviceID != ids[1] {
		t.Fatalf("after clearing one: %+v", p)
	}
	expect("DELETE", "/api/map/positions", "", 204)
	if p := getMap().Positions; len(p) != 0 {
		t.Fatalf("after clearing all: %+v", p)
	}
	// A deleted device takes its position along.
	expect("PUT", pos(ids[2]), `{"x":1,"y":1}`, 204)
	expect("DELETE", fmt.Sprintf("/api/devices/%d", ids[2]), "", 204)
	if p := getMap().Positions; len(p) != 0 {
		t.Fatalf("after deleting the device: %+v", p)
	}

	var site siteJSON
	mustDecodeJSON(t, expect("POST", "/api/sites", `{"name":"POP Norte"}`, http.StatusCreated), &site)
	two := fmt.Sprintf("[%d,%d]", ids[0], ids[1])
	expect("POST", "/api/devices/site", fmt.Sprintf(`{"device_ids":[],"site_id":%d}`, site.ID), 422)
	expect("POST", "/api/devices/site", `{"device_ids":`+two+`}`, 422)
	expect("POST", "/api/devices/site", `{"device_ids":`+two+`,"site_id":999999}`, 422)
	for _, d := range getMap().Devices {
		if d.SiteID != nil {
			t.Fatalf("a refused call changed %s", d.Name)
		}
	}
	if b := string(expect("POST", "/api/devices/site", fmt.Sprintf(`{"device_ids":%s,"site_id":%d}`, two, site.ID), 200)); !strings.Contains(b, `"updated":2`) {
		t.Fatalf("bulk site: %s", b)
	}
	for _, d := range getMap().Devices {
		if d.SiteID == nil || *d.SiteID != site.ID {
			t.Fatalf("%s did not get the site", d.Name)
		}
	}
	expect("POST", "/api/devices/site", fmt.Sprintf(`{"device_ids":[%d],"site_id":null}`, ids[0]), 200)
	for _, d := range getMap().Devices {
		if (d.SiteID == nil) != (d.ID == ids[0]) {
			t.Fatalf("null must clear only the chosen device: %+v", d)
		}
	}
}
