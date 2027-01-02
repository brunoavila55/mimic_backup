// Package snmptest has an SNMP agent for the tests.
package snmptest

import (
	"cmp"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/gosnmp/gosnmp"
)

// Agent answers from a fixed list of values.
type Agent struct {
	Community string
	OnlyV1    bool
	// Values returns what the device has now, by OID with the dot in front.
	Values func() map[string]any
	conn   net.PacketConn
}

// Listen starts the agent and returns its port.
func (a *Agent) Listen(address string) (uint16, error) {
	conn, err := net.ListenPacket("udp", address)
	if err != nil {
		return 0, err
	}
	a.conn = conn
	go a.serve()
	return uint16(conn.LocalAddr().(*net.UDPAddr).Port), nil //nolint:gosec // a port
}

// Close stops the agent.
func (a *Agent) Close() { _ = a.conn.Close() }

func compare(a, b string) int {
	return slices.CompareFunc(strings.Split(a, ".")[1:], strings.Split(b, ".")[1:], func(x, y string) int {
		i, _ := strconv.Atoi(x)
		j, _ := strconv.Atoi(y)
		return cmp.Compare(i, j)
	})
}

func pdu(oid string, v any) gosnmp.SnmpPDU {
	p := gosnmp.SnmpPDU{Name: oid, Value: v}
	switch x := v.(type) {
	case string:
		p.Type = gosnmp.OctetString
		if strings.HasPrefix(x, ".1.3.") {
			p.Type = gosnmp.ObjectIdentifier
		}
	case int:
		p.Type = gosnmp.Integer
	case uint:
		p.Type = gosnmp.Gauge32
	case uint32:
		p.Type = gosnmp.Counter32
	case uint64:
		p.Type = gosnmp.Counter64
	default:
		p.Type, p.Value = gosnmp.NoSuchInstance, nil
	}
	return p
}

func (a *Agent) serve() {
	buf := make([]byte, 65535)
	for {
		n, from, err := a.conn.ReadFrom(buf)
		if err != nil {
			return
		}
		decoder := gosnmp.GoSNMP{Version: gosnmp.Version2c}
		in, err := decoder.SnmpDecodePacket(append([]byte(nil), buf[:n]...))
		if err != nil || in.Community != a.Community || a.OnlyV1 && in.Version != gosnmp.Version1 {
			continue // as a real one: silence
		}
		values := a.Values()
		all := make([]string, 0, len(values))
		for k := range values {
			all = append(all, k)
		}
		slices.SortFunc(all, compare)
		next := func(oid string) int {
			i, found := slices.BinarySearchFunc(all, oid, compare)
			if found {
				i++
			}
			return i
		}
		out := &gosnmp.SnmpPacket{Version: in.Version, Community: in.Community, PDUType: gosnmp.GetResponse, RequestID: in.RequestID}
		refuse := func(v gosnmp.SnmpPDU) {
			out.Error, out.ErrorIndex = gosnmp.NoSuchName, 1
			out.Variables = append(out.Variables, gosnmp.SnmpPDU{Name: v.Name, Type: gosnmp.Null})
		}
		for _, v := range in.Variables {
			switch in.PDUType {
			case gosnmp.GetRequest:
				if value, ok := values[v.Name]; ok {
					out.Variables = append(out.Variables, pdu(v.Name, value))
				} else if in.Version == gosnmp.Version1 {
					refuse(v)
				} else {
					out.Variables = append(out.Variables, gosnmp.SnmpPDU{Name: v.Name, Type: gosnmp.NoSuchInstance})
				}
			case gosnmp.GetNextRequest, gosnmp.GetBulkRequest:
				times := 1
				if in.PDUType == gosnmp.GetBulkRequest {
					times = int(in.MaxRepetitions)
				}
				i := next(v.Name)
				if i >= len(all) && in.Version == gosnmp.Version1 {
					refuse(v)
				} else if i >= len(all) {
					out.Variables = append(out.Variables, gosnmp.SnmpPDU{Name: v.Name, Type: gosnmp.EndOfMibView})
				}
				for ; times > 0 && i < len(all); i, times = i+1, times-1 {
					out.Variables = append(out.Variables, pdu(all[i], values[all[i]]))
				}
			}
		}
		if raw, err := out.MarshalMsg(); err == nil {
			_, _ = a.conn.WriteTo(raw, from)
		}
	}
}
