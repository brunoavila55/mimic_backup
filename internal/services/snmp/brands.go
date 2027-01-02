package snmp

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/gosnmp/gosnmp"

	"mimic/internal/network/metrics"
)

// Each brand says the same things in its own place. The numbers come from the MIB of each one.
const (
	hrProcessorLoad = ".1.3.6.1.2.1.25.3.3.1.2"
	entPhysicalName = ".1.3.6.1.2.1.47.1.1.1.1.7"
	hrStorageSize   = ".1.3.6.1.2.1.25.2.3.1.5.65536" // the main memory of RouterOS
	hrStorageUsed   = ".1.3.6.1.2.1.25.2.3.1.6.65536"

	dot11Product = ".1.2.840.10036.3.1.2.1.3"
	dot11Version = ".1.2.840.10036.3.1.2.1.4"

	mikrotikHealth   = ".1.3.6.1.4.1.14988.1.1.3"
	mikrotikOptical  = ".1.3.6.1.4.1.14988.1.1.19.1.1"
	mikrotikStation  = ".1.3.6.1.4.1.14988.1.1.1.1.1"
	mikrotikWireless = ".1.3.6.1.4.1.14988.1.1.1.3.1"

	ubntStat   = ".1.3.6.1.4.1.41112.1.4.5.1"
	ubntAirMax = ".1.3.6.1.4.1.41112.1.4.6.1"
	ubntCPU    = ".1.3.6.1.4.1.41112.1.4.8.3.0"

	huaweiState   = ".1.3.6.1.4.1.2011.5.25.31.1.1.1.1"
	huaweiOptical = ".1.3.6.1.4.1.2011.5.25.31.1.1.3.1"

	ciscoProcess     = ".1.3.6.1.4.1.9.9.109.1.1.1.1"
	ciscoPool        = ".1.3.6.1.4.1.9.9.48.1.1.1"
	ciscoTemperature = ".1.3.6.1.4.1.9.9.13.1.3.1"
	ciscoSensor      = ".1.3.6.1.4.1.9.9.91.1.1.1.1"

	juniperParts = ".1.3.6.1.4.1.2636.3.1.13.1"
	juniperDOM   = ".1.3.6.1.4.1.2636.3.60.1.1.1.1"
)

func sortPorts(ports []metrics.Port) {
	slices.SortFunc(ports, func(a, b metrics.Port) int { return cmp.Compare(a.Index, b.Index) })
}

// brand finds the brand by the number that each company has in SNMP, and the names of its parts.
func (s *session) brand(object string, id *metrics.Identity) (string, error) {
	number, _, _ := strings.Cut(strings.TrimPrefix(object, ".1.3.6.1.4.1."), ".")
	switch number {
	case "14988":
		return "mikrotik", nil
	case "2636":
		return "juniper", nil
	case "2011", "9":
		names, err := s.walk(entPhysicalName)
		if err != nil {
			return "", err
		}
		id.Parts = make(map[int]string, len(names))
		for index, n := range names {
			if i, err := strconv.Atoi(index); err == nil {
				id.Parts[i] = text(n)
			}
		}
		if number == "9" {
			return "cisco", nil
		}
		return "huawei", nil
	case "41112", "10002", "8072": // airOS uses the number of the program that answers, so the radio has to say it
		radio, err := s.walk(ubntStat + ".5")
		if err != nil {
			return "", err
		}
		if len(radio) == 0 && number != "41112" {
			return "", nil
		}
		for i, oid := range []string{dot11Product, dot11Version} {
			list, err := s.walk(oid)
			if err != nil {
				return "", err
			}
			for _, v := range list {
				if i == 0 {
					id.About = text(v)
				} else {
					id.About += ", " + text(v)
				}
				break
			}
		}
		return "ubiquiti", nil
	}
	return "", nil
}

// table is a walk over some columns, by index.
type table struct {
	columns map[string]map[string]gosnmp.SnmpPDU
}

func (s *session) table(entry string, columns ...string) (table, error) {
	t := table{map[string]map[string]gosnmp.SnmpPDU{}}
	for _, c := range columns {
		list, err := s.walk(entry + "." + c)
		if err != nil {
			return t, err
		}
		t.columns[c] = list
		if len(list) == 0 && c == columns[0] {
			break // it does not have this table
		}
	}
	return t, nil
}

// rows are in the order of the device.
func (t table) rows(column string) []string {
	rows := make([]string, 0, len(t.columns[column]))
	for k := range t.columns[column] {
		rows = append(rows, k)
	}
	slices.SortFunc(rows, func(a, b string) int {
		return slices.CompareFunc(strings.Split(a, "."), strings.Split(b, "."), func(x, y string) int {
			i, _ := strconv.Atoi(x)
			j, _ := strconv.Atoi(y)
			return cmp.Compare(i, j)
		})
	})
	return rows
}

func (t table) text(column, row string) string { return text(t.columns[column][row]) }
func (t table) number(column, row string) (float64, bool) {
	p, ok := t.columns[column][row]
	if !ok {
		return 0, false
	}
	return number(p)
}

// list collects values that make sense. Brands fill what they do not measure with zeros or limits.
type list []metrics.Value

func (l *list) add(kind, instance string, v, low, high float64) {
	if !math.IsNaN(v) && v >= low && v <= high {
		*l = append(*l, metrics.Value{Kind: kind, Instance: instance, Value: v})
	}
}
func (l *list) percent(kind, instance string, v float64) { l.add(kind, instance, v, 0, 100) }
func (l *list) heat(instance string, v float64)          { l.add(metrics.Temperature, instance, v, -60, 200) }

// light is the power of an optical module, in dBm. Without light, some say -40 and others say nothing.
func (l *list) light(kind, instance string, v float64) {
	if v != 0 {
		l.add(kind, instance, v, -45, 20)
	}
}

func (s *session) sensors(id *metrics.Identity) ([]metrics.Value, error) {
	port := func(index string) string {
		for _, p := range id.Ports {
			if strconv.Itoa(p.Index) == index {
				return p.Name
			}
		}
		return ""
	}
	var l list
	steps := []func(*list) error{s.processor}
	switch id.Brand {
	case "mikrotik":
		steps = append(steps, s.mikrotik, s.mikrotikLight, func(l *list) error { return s.mikrotikRadio(l, port) })
	case "ubiquiti":
		steps = []func(*list) error{s.ubiquiti}
	case "huawei":
		steps = []func(*list) error{func(l *list) error { return s.huawei(l, id.Parts) }}
	case "cisco":
		steps = []func(*list) error{s.cisco, func(l *list) error { return s.ciscoSensors(l, id.Parts) }}
	case "juniper":
		steps = []func(*list) error{func(l *list) error { return s.juniper(l, port) }}
	}
	for _, step := range steps {
		if err := step(&l); err != nil {
			return nil, err
		}
	}
	return l, nil
}

// processor is the mean of the cores, by the standard MIB.
func (s *session) processor(l *list) error {
	cores, err := s.walk(hrProcessorLoad)
	if err != nil || len(cores) == 0 {
		return err
	}
	sum := 0.0
	for _, c := range cores {
		v, _ := number(c)
		sum += v
	}
	l.percent(metrics.CPU, "", sum/float64(len(cores)))
	return nil
}

func (s *session) mikrotik(l *list) error {
	old := [3]string{mikrotikHealth + ".8.0", mikrotikHealth + ".10.0", mikrotikHealth + ".11.0"}
	got, err := s.get(hrStorageSize, hrStorageUsed, old[0], old[1], old[2])
	if err != nil {
		return err
	}
	size, _ := number(got[hrStorageSize])
	if used, ok := number(got[hrStorageUsed]); ok && size > 0 {
		l.percent(metrics.Memory, "", used/size*100)
	}
	health, err := s.table(mikrotikHealth+".100.1", "2", "3", "4")
	if err != nil {
		return err
	}
	rows := health.rows("3")
	for _, r := range rows {
		name := health.text("2", r)
		v, _ := health.number("3", r)
		switch unit, _ := health.number("4", r); unit {
		case 1:
			l.heat(name, v)
		case 3:
			l.add(metrics.Voltage, name, v/10, 1, 1000)
		case 5:
			l.add(metrics.Power, name, v/10, 0.1, 1e5)
		}
	}
	if len(rows) == 0 { // RouterOS 6
		if v, ok := number(got[old[0]]); ok {
			l.add(metrics.Voltage, "voltage", v/10, 1, 1000)
		}
		for i, name := range []string{"temperature", "cpu-temperature"} {
			if v, ok := number(got[old[i+1]]); ok && v != 0 {
				l.heat(name, v/10)
			}
		}
	}
	return nil
}

func (s *session) mikrotikLight(l *list) error {
	t, err := s.table(mikrotikOptical, "2", "6", "9", "10")
	if err != nil {
		return err
	}
	for _, r := range t.rows("2") {
		name := t.text("2", r)
		if v, ok := t.number("10", r); ok {
			l.light(metrics.OpticalRx, name, v/1000)
		}
		if v, ok := t.number("9", r); ok {
			l.light(metrics.OpticalTx, name, v/1000)
		}
		if v, ok := t.number("6", r); ok && v != 0 {
			l.heat(name, v)
		}
	}
	return nil
}

func (s *session) mikrotikRadio(l *list, port func(string) string) error {
	station, err := s.table(mikrotikStation, "4")
	if err != nil {
		return err
	}
	for _, r := range station.rows("4") {
		v, _ := station.number("4", r)
		l.add(metrics.Signal, port(r), v, -120, -1)
	}
	point, err := s.table(mikrotikWireless, "6", "9", "10")
	if err != nil {
		return err
	}
	for _, r := range point.rows("6") {
		v, _ := point.number("6", r)
		l.add(metrics.Clients, port(r), v, 0, 1e5)
		if v, ok := point.number("9", r); ok {
			l.add(metrics.Noise, port(r), v, -130, -1)
		}
		if v, ok := point.number("10", r); ok {
			l.percent(metrics.Quality, port(r), v)
		}
	}
	return nil
}

func (s *session) ubiquiti(l *list) error {
	t, err := s.table(ubntStat, "5", "7", "8", "9", "10", "15")
	if err != nil {
		return err
	}
	for _, r := range t.rows("5") {
		v, _ := t.number("5", r)
		l.add(metrics.Signal, "", v, -120, -1)
		if v, ok := t.number("7", r); ok {
			if v > 100 {
				v /= 10 // some versions of airOS send tenths
			}
			l.percent(metrics.Quality, "", v)
		}
		if v, ok := t.number("8", r); ok {
			l.add(metrics.Noise, "", v, -130, -1)
		}
		if v, ok := t.number("9", r); ok {
			l.add(metrics.TxRate, "", v, 1, 1e11)
		}
		if v, ok := t.number("10", r); ok {
			l.add(metrics.RxRate, "", v, 1, 1e11)
		}
		if v, ok := t.number("15", r); ok {
			l.add(metrics.Clients, "", v, 0, 1e4)
		}
	}
	if q, err := s.walk(ubntAirMax + ".3"); err != nil {
		return err
	} else {
		for _, p := range q {
			v, _ := number(p)
			l.percent(metrics.AirMax, "", v)
		}
	}
	got, err := s.get(ubntCPU)
	if v, ok := number(got[ubntCPU]); ok {
		l.percent(metrics.CPU, "", v)
	}
	return err
}

func (s *session) huawei(l *list, parts map[int]string) error {
	name := func(row string) string { i, _ := strconv.Atoi(row); return parts[i] }
	t, err := s.table(huaweiState, "11", "5", "7")
	if err != nil {
		return err
	}
	for _, r := range t.rows("11") {
		cpu, _ := t.number("5", r)
		memory, _ := t.number("7", r)
		if memory > 0 { // only a board with a processor has memory
			l.percent(metrics.CPU, name(r), cpu)
			l.percent(metrics.Memory, name(r), memory)
		}
		if v, _ := t.number("11", r); v > 0 {
			l.heat(name(r), v)
		}
	}
	light, err := s.table(huaweiOptical, "8", "9")
	if err != nil {
		return err
	}
	for _, r := range light.rows("8") {
		v, _ := light.number("8", r)
		l.light(metrics.OpticalRx, name(r), v/100)
		if v, ok := light.number("9", r); ok {
			l.light(metrics.OpticalTx, name(r), v/100)
		}
	}
	return nil
}

func (s *session) cisco(l *list) error {
	loads, err := s.table(ciscoProcess, "7") // of the last minute
	if err != nil {
		return err
	}
	for i, r := range loads.rows("7") {
		name := ""
		if i > 0 {
			name = "CPU " + r
		}
		v, _ := loads.number("7", r)
		l.percent(metrics.CPU, name, v)
	}
	pool, err := s.table(ciscoPool, "2", "5", "6")
	if err != nil {
		return err
	}
	for _, r := range pool.rows("5") {
		used, _ := pool.number("5", r)
		if free, _ := pool.number("6", r); used+free > 0 {
			l.percent(metrics.Memory, pool.text("2", r), used/(used+free)*100)
		}
	}
	heat, err := s.table(ciscoTemperature, "3", "2")
	if err != nil {
		return err
	}
	for _, r := range heat.rows("3") {
		if v, _ := heat.number("3", r); v > 0 {
			l.heat(heat.text("2", r), v)
		}
	}
	return nil
}

// ciscoSensors reads values that come with their own unit, scale and precision.
func (s *session) ciscoSensors(l *list, parts map[int]string) error {
	t, err := s.table(ciscoSensor, "1", "2", "3", "4")
	if err != nil {
		return err
	}
	for _, r := range t.rows("4") {
		v, _ := t.number("4", r)
		scale, _ := t.number("2", r)
		precision, _ := t.number("3", r)
		v *= math.Pow(10, (scale-9)*3-precision)
		i, _ := strconv.Atoi(r)
		name := parts[i]
		switch unit, _ := t.number("1", r); unit {
		case 8:
			l.heat(name, v)
		case 14:
			kind := metrics.OpticalRx
			if low := strings.ToLower(name); strings.Contains(low, "transmit") || strings.Contains(low, "tx") {
				kind = metrics.OpticalTx
			}
			l.light(kind, name, v)
		}
	}
	return nil
}

func (s *session) juniper(l *list, port func(string) string) error {
	t, err := s.table(juniperParts, "5", "7", "8", "11")
	if err != nil {
		return err
	}
	for _, r := range t.rows("5") {
		name := t.text("5", r)
		if memory, _ := t.number("11", r); memory > 0 {
			cpu, _ := t.number("8", r)
			l.percent(metrics.CPU, name, cpu)
			l.percent(metrics.Memory, name, memory)
		}
		if v, _ := t.number("7", r); v > 0 {
			l.heat(name, v)
		}
	}
	light, err := s.table(juniperDOM, "5", "7", "8")
	if err != nil {
		return err
	}
	for _, r := range light.rows("5") {
		name := port(r)
		v, _ := light.number("5", r)
		l.light(metrics.OpticalRx, name, v/100)
		if v, ok := light.number("7", r); ok {
			l.light(metrics.OpticalTx, name, v/100)
		}
		if v, ok := light.number("8", r); ok && v != 0 {
			l.heat(name, v)
		}
	}
	return nil
}
