package metrics

import (
	"testing"
	"time"
)

func TestUnderstand(t *testing.T) {
	tags := map[string]string{"interface": "GE0/0/1", "description": "Saída"}
	for _, c := range []struct {
		item Item
		want chosen
	}{
		// The templates that come with Zabbix.
		{Item{Name: "Interface GE0/0/1(Saída): Bits received", Key: "net.if.in[ifHCInOctets.7]", Units: "bps", Type: 3, Tags: tags}, chosen{kind: In, instance: "GE0/0/1", alias: "Saída", position: 7, factor: 1}},
		{Item{Name: "Interface GE0/0/1(Saída): Bits sent", Key: "net.if.out[ifHCOutOctets.7]", Units: "bps", Type: 3}, chosen{kind: Out, instance: "GE0/0/1", alias: "Saída", position: 7, factor: 1}},
		{Item{Name: "Interface Eth-Trunk1(): Speed", Key: "net.if.speed[ifHighSpeed.9]", Units: "bps", Type: 3}, chosen{kind: portSpeed, instance: "Eth-Trunk1", position: 9, factor: 1}},
		{Item{Name: "Interface Eth-Trunk1(): Operational status", Key: "net.if.status[ifOperStatus.9]", Type: 3}, chosen{kind: portStatus, instance: "Eth-Trunk1", position: 9, factor: 1}},
		{Item{Name: "MPU Board 3: CPU utilization", Key: "system.cpu.util[hwEntityCpuUsage.67108873]", Units: "%"}, chosen{kind: CPU, instance: "MPU Board 3", factor: 1}},
		{Item{Name: "Memory utilization", Key: "vm.memory.util[memoryUsedPercentage]", Units: "%"}, chosen{kind: Memory, factor: 1}},
		{Item{Name: "LPU 1: Temperature", Key: "sensor.temp.value[hwEntityTemperature.1]", Units: "°C"}, chosen{kind: Temperature, instance: "LPU 1", factor: 1}},
		{Item{Name: "Uptime (network)", Key: "system.net.uptime[sysUpTime.0]", Units: "uptime", Type: 3}, chosen{kind: uptime, factor: 1}},
		// Templates that people write.
		{Item{Name: "Tráfego de entrada na GigabitEthernet0/1/2", Key: "trafego[1]", Units: "Bps"}, chosen{kind: In, instance: "GigabitEthernet0/1/2", factor: 8}},
		{Item{Name: "Outgoing traffic on ether1", Key: "ifOutOctets[ether1]", Units: "bps", Type: 3}, chosen{kind: Out, instance: "ether1", factor: 1}},
		{Item{Name: "GE0/0/1: Optical Rx power", Key: "optico.rx[1]", Units: "dBm"}, chosen{kind: OpticalRx, instance: "GE0/0/1", factor: 1}},
		{Item{Name: "GE0/0/1: Transmit power", Key: "hwEntityOpticalTxPower[1]", Units: "dBm"}, chosen{kind: OpticalTx, instance: "GE0/0/1", factor: 1}},
		{Item{Name: "Signal strength", Key: "ubnt.signal", Units: "dBm"}, chosen{kind: Signal, factor: 1}},
	} {
		got, ok := understand(c.item)
		got.itemType = 0
		if !ok || got != c.want {
			t.Errorf("%s: %+v %v", c.item.Name, got, ok)
		}
	}
	for _, i := range []Item{
		{Name: "ICMP loss", Key: "icmppingloss", Units: "%"},
		{Name: "Interface GE0/0/1(): Inbound packets with errors", Key: "net.if.in.errors[ifInErrors.7]", Type: 3, Tags: tags},
		{Name: "Interface <pppoe-x>(): Bits received", Key: "net.if.in[ifHCInOctets.8]", Units: "bps", Type: 3},
		{Name: "CPU idle", Key: "system.cpu.util[,idle]", Units: "%"},
		{Name: "Disk: Space utilization", Key: "vfs.fs.pused[1]", Units: "%"},
	} {
		if got, ok := understand(i); ok {
			t.Errorf("%s: %+v", i.Name, got)
		}
	}
}

func TestPaceHoldAndGather(t *testing.T) {
	at := time.Now().Add(-3 * time.Hour).Truncate(5 * time.Minute)
	p := func(minute int, v float32) Point {
		return Point{at.Add(time.Duration(minute) * time.Minute), v, v, v}
	}
	if got := pace([]Point{p(0, 1), p(3, 1), p(6, 1), p(60, 1)}, 60); got != 180 {
		t.Error(got)
	}
	got := gather([]Point{p(0, 2), p(1, 4), p(5, 9)}, 300)
	if len(got) != 2 || got[0].Low != 2 || got[0].Mean != 3 || got[0].High != 4 || got[1].Mean != 9 {
		t.Error(got)
	}
	// It stays until the next value, and a long silence stays empty.
	if got := hold([]Point{p(0, 2), p(60, 4), p(175, 5)}, 300); len(got) < 15 || got[11].Mean != 2 || got[13].At.Sub(got[12].At) < time.Hour {
		t.Error(len(got), got)
	}
}
