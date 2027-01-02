package snmp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"testing"
	"time"

	"mimic/internal/network/metrics"
	"mimic/internal/services/snmp/snmptest"
)

func start(t *testing.T, a *snmptest.Agent) metrics.Target {
	t.Helper()
	port, err := a.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return metrics.Target{Address: "127.0.0.1", Port: port, Secrets: metrics.Secrets{Community: a.Community}}
}

func fixed(v map[string]any) func() map[string]any { return func() map[string]any { return v } }

func system(object, about string) map[string]any {
	return map[string]any{sysDescr: about, sysObjectID: object, sysUpTime: uint(360000)}
}

func values(r *metrics.Reading) map[string]float64 {
	out := map[string]float64{}
	for _, v := range r.Values {
		out[v.Kind+":"+v.Instance] = v.Value
	}
	return out
}

func both(t *testing.T, to metrics.Target) (*metrics.Identity, *metrics.Reading) {
	t.Helper()
	reader := Reader{Timeout: 150 * time.Millisecond}
	id, err := reader.Identify(context.Background(), to)
	if err != nil {
		t.Fatal(err)
	}
	to.OnlyV1 = id.OnlyV1
	r, err := reader.Read(context.Background(), to, id, true)
	if err != nil {
		t.Fatal(err)
	}
	return id, r
}

func near(t *testing.T, got map[string]float64, want map[string]float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("values = %v, want %v", got, want)
	}
	for k, w := range want {
		if d := got[k] - w; d > 0.001 || d < -0.001 {
			t.Errorf("%s = %v, want %v", k, got[k], w)
		}
	}
}

func TestMikroTik(t *testing.T) {
	v := system(".1.3.6.1.4.1.14988.1", "RouterOS CCR2116")
	for i := 1; i <= 30; i++ { // more than one packet
		n := fmt.Sprintf(".%d", i)
		v[ifName+n], v[ifType+n], v[ifAlias+n] = fmt.Sprintf("ether%d", i), 6, fmt.Sprintf("porta %d", i)
		v[ifHighSpeed+n], v[ifOperStatus+n], v[ifHCInOctets+n], v[ifHCOutOctets+n] = uint(1000), 1+i%2, uint64(i)<<33, uint64(i)
		v[ifInErrors+n], v[ifOutErrors+n] = uint32(1), uint32(2)
	}
	v[ifName+".99"], v[ifType+".99"] = "<pppoe-cliente>", 23
	v[ifName+".98"], v[ifType+".98"] = "lo", 24
	maps.Copy(v, map[string]any{
		hrProcessorLoad + ".1": 10, hrProcessorLoad + ".2": 30, hrStorageSize: 1000, hrStorageUsed: 250,
		mikrotikHealth + ".100.1.2.13": "voltage", mikrotikHealth + ".100.1.3.13": 241, mikrotikHealth + ".100.1.4.13": 3,
		mikrotikHealth + ".100.1.2.14": "cpu-temperature", mikrotikHealth + ".100.1.3.14": 47, mikrotikHealth + ".100.1.4.14": 1,
		mikrotikHealth + ".100.1.2.15": "fan1-speed", mikrotikHealth + ".100.1.3.15": 4000, mikrotikHealth + ".100.1.4.15": 2,
		mikrotikOptical + ".2.3": "sfp1", mikrotikOptical + ".6.3": uint(41), mikrotikOptical + ".9.3": -2113, mikrotikOptical + ".10.3": -18250,
	})
	id, r := both(t, start(t, &snmptest.Agent{Community: "consulta", Values: fixed(v)}))
	if id.Brand != "mikrotik" || id.About != "RouterOS CCR2116" || id.OnlyV1 || len(id.Ports) != 30 || len(r.Ports) != 30 {
		t.Fatalf("identity = %+v, %d ports", id, len(r.Ports))
	}
	if p := r.Ports[1]; p.Name != "ether2" || p.Alias != "porta 2" || p.SpeedMbps != 1000 || !p.Up || !p.Wide || p.In != 2<<33 || p.Out != 2 || p.Errors != 3 || r.Ports[0].Up {
		t.Errorf("port = %+v", p)
	}
	if r.Uptime != time.Hour {
		t.Errorf("uptime = %v", r.Uptime)
	}
	near(t, values(r), map[string]float64{"cpu:": 20, "memoria:": 25, "tensao:voltage": 24.1, "temperatura:cpu-temperature": 47, "temperatura:sfp1": 41, "optica_rx:sfp1": -18.25, "optica_tx:sfp1": -2.113})
}

// The old radios speak only version 1, without counters of 64 bits.
func TestUbiquitiV1(t *testing.T) {
	v := system(".1.3.6.1.4.1.10002.1", "Linux 2.6.33")
	maps.Copy(v, map[string]any{
		ifDescr + ".1": "lo", ifType + ".1": 24, ifDescr + ".5": "ath0", ifType + ".5": 6, ifSpeed + ".5": uint(300000000),
		ifOperStatus + ".5": 1, ifInOctets + ".5": uint32(100), ifOutOctets + ".5": uint32(200),
		dot11Product + ".5": "AirGrid M5 HP", dot11Version + ".5": "XW.ar934x.v6.3.11",
		ubntStat + ".5.1": -61, ubntStat + ".7.1": 985, ubntStat + ".8.1": -96, ubntStat + ".9.1": 135000000, ubntStat + ".10.1": 120000000, ubntStat + ".15.1": 1,
		ubntAirMax + ".3.1": 88,
	})
	id, r := both(t, start(t, &snmptest.Agent{Community: "public", OnlyV1: true, Values: fixed(v)}))
	if id.Brand != "ubiquiti" || !id.OnlyV1 || id.About != "AirGrid M5 HP, XW.ar934x.v6.3.11" {
		t.Fatalf("identity = %+v", id)
	}
	if len(r.Ports) != 1 || r.Ports[0].Name != "ath0" || r.Ports[0].Wide || r.Ports[0].In != 100 || r.Ports[0].SpeedMbps != 300 {
		t.Errorf("ports = %+v", r.Ports)
	}
	near(t, values(r), map[string]float64{"sinal:": -61, "ccq:": 98.5, "ruido:": -96, "taxa_tx:": 135e6, "taxa_rx:": 120e6, "clientes:": 1, "airmax:": 88})
}

func TestBigBrands(t *testing.T) {
	entity := func(i int, name string) map[string]any {
		return map[string]any{fmt.Sprintf("%s.%d", entPhysicalName, i): name}
	}
	huawei := system(".1.3.6.1.4.1.2011.2.1", "Huawei VRP")
	maps.Copy(huawei, entity(9, "MPU 9"))
	maps.Copy(huawei, entity(50, "GigabitEthernet0/1/0"))
	maps.Copy(huawei, map[string]any{
		huaweiState + ".5.9": 12, huaweiState + ".7.9": 44, huaweiState + ".11.9": 39, huaweiState + ".5.50": 0, huaweiState + ".7.50": 0, huaweiState + ".11.50": 2147483647,
		huaweiOptical + ".8.50": -1234, huaweiOptical + ".9.50": -210,
	})
	cisco := system(".1.3.6.1.4.1.9.1.1", "Cisco IOS")
	maps.Copy(cisco, entity(7, "Te0/1 Receive Power Sensor"))
	maps.Copy(cisco, map[string]any{
		ciscoProcess + ".7.1": uint(7), ciscoPool + ".2.1": "Processor", ciscoPool + ".5.1": uint(30), ciscoPool + ".6.1": uint(70),
		ciscoSensor + ".1.7": 14, ciscoSensor + ".2.7": 9, ciscoSensor + ".3.7": 1, ciscoSensor + ".4.7": -73,
	})
	juniper := system(".1.3.6.1.4.1.2636.1.1.1.2.29", "Juniper MX")
	maps.Copy(juniper, map[string]any{
		ifName + ".512": "xe-0/0/0", ifType + ".512": 6, ifOperStatus + ".512": 1, ifName + ".6": "lsi", ifType + ".6": 53,
		juniperParts + ".5.9.1.0.0": "Routing Engine 0", juniperParts + ".7.9.1.0.0": 33, juniperParts + ".8.9.1.0.0": 5, juniperParts + ".11.9.1.0.0": 21,
		juniperDOM + ".5.512": -301, juniperDOM + ".7.512": -188, juniperDOM + ".8.512": 29,
	})
	for brand, c := range map[string]struct{ has, want map[string]any }{
		"huawei":  {huawei, map[string]any{"cpu:MPU 9": 12.0, "memoria:MPU 9": 44.0, "temperatura:MPU 9": 39.0, "optica_rx:GigabitEthernet0/1/0": -12.34, "optica_tx:GigabitEthernet0/1/0": -2.1}},
		"cisco":   {cisco, map[string]any{"cpu:": 7.0, "memoria:Processor": 30.0, "optica_rx:Te0/1 Receive Power Sensor": -7.3}},
		"juniper": {juniper, map[string]any{"cpu:Routing Engine 0": 5.0, "memoria:Routing Engine 0": 21.0, "temperatura:Routing Engine 0": 33.0, "optica_rx:xe-0/0/0": -3.01, "optica_tx:xe-0/0/0": -1.88, "temperatura:xe-0/0/0": 29.0}},
	} {
		t.Run(brand, func(t *testing.T) {
			id, r := both(t, start(t, &snmptest.Agent{Community: "c", Values: fixed(c.has)}))
			if id.Brand != brand {
				t.Errorf("brand = %q", id.Brand)
			}
			want := map[string]float64{}
			for k, v := range c.want {
				want[k] = v.(float64)
			}
			near(t, values(r), want)
		})
	}
}

func TestSilence(t *testing.T) {
	to := start(t, &snmptest.Agent{Community: "certa", Values: fixed(system(".1", "x"))})
	to.Community = "errada"
	if _, err := (Reader{Timeout: 50 * time.Millisecond}).Identify(context.Background(), to); !errors.Is(err, metrics.ErrNoAnswer) {
		t.Errorf("error = %v", err)
	}
}
