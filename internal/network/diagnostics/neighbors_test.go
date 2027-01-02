package diagnostics

import (
	"slices"
	"testing"
)

func TestParseNeighbors(t *testing.T) {
	const text = ` 0 interface=sfp-sfpplus1,bridge address=192.0.2.1 address4=192.0.2.1 
   mac-address=00:00:5E:00:53:01 identity="CORE NORTE" platform="MikroTik" 
   version="7.16 (stable)" interface-name="bridge/sfp-sfpplus3" discovered-by=cdp,lldp,mndp 

 1 interface="ether 2" mac-address=00:00:5E:00:53:02 identity="SW-01" 
   system-description="interface=fake identity=fake"
 2 interface=ether3 mac-address=00:00:5E:00:53:03 identity="" 
`
	want := []Neighbor{
		{Port: "sfp-sfpplus1", Identity: "CORE NORTE", Address: "192.0.2.1", RemotePort: "sfp-sfpplus3"},
		{Port: "ether 2", Identity: "SW-01"},
	}
	if got := parseNeighbors(text); !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	if got := parseNeighbors("no such item"); len(got) != 0 {
		t.Error(got)
	}
}
