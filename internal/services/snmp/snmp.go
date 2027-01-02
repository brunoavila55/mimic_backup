// Package snmp reads the state of devices by SNMP. It never writes: there is no SET here.
package snmp

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"

	"mimic/internal/network/metrics"
)

const (
	sysDescr    = ".1.3.6.1.2.1.1.1.0"
	sysObjectID = ".1.3.6.1.2.1.1.2.0"
	sysUpTime   = ".1.3.6.1.2.1.1.3.0"

	ifDescr       = ".1.3.6.1.2.1.2.2.1.2"
	ifType        = ".1.3.6.1.2.1.2.2.1.3"
	ifSpeed       = ".1.3.6.1.2.1.2.2.1.5"
	ifOperStatus  = ".1.3.6.1.2.1.2.2.1.8"
	ifInOctets    = ".1.3.6.1.2.1.2.2.1.10"
	ifInErrors    = ".1.3.6.1.2.1.2.2.1.14"
	ifOutOctets   = ".1.3.6.1.2.1.2.2.1.16"
	ifOutErrors   = ".1.3.6.1.2.1.2.2.1.20"
	ifName        = ".1.3.6.1.2.1.31.1.1.1.1"
	ifHCInOctets  = ".1.3.6.1.2.1.31.1.1.1.6"
	ifHCOutOctets = ".1.3.6.1.2.1.31.1.1.1.10"
	ifHighSpeed   = ".1.3.6.1.2.1.31.1.1.1.15"
	ifAlias       = ".1.3.6.1.2.1.31.1.1.1.18"

	mostPorts = 1000
	perGet    = 24 // small enough for one packet
)

// Reader reads devices. The zero value is ready to use.
type Reader struct {
	Timeout time.Duration // for each packet, 3 seconds when zero
}

type session struct {
	*gosnmp.GoSNMP
}

func (r Reader) open(ctx context.Context, t metrics.Target) (*session, error) {
	g := &gosnmp.GoSNMP{
		Target: t.Address, Port: t.Port, Context: ctx, Timeout: r.Timeout, Retries: 1, MaxOids: 60, MaxRepetitions: 20,
		Transport: "udp", Version: gosnmp.Version2c, Community: t.Community,
	}
	if g.Timeout == 0 {
		g.Timeout = 3 * time.Second
	}
	if t.OnlyV1 {
		g.Version = gosnmp.Version1
	}
	if t.V3 {
		auth := map[string]gosnmp.SnmpV3AuthProtocol{"": gosnmp.NoAuth, "md5": gosnmp.MD5, "sha": gosnmp.SHA, "sha256": gosnmp.SHA256, "sha512": gosnmp.SHA512}
		privacy := map[string]gosnmp.SnmpV3PrivProtocol{"": gosnmp.NoPriv, "des": gosnmp.DES, "aes": gosnmp.AES, "aes256": gosnmp.AES256}
		g.Version, g.Community, g.SecurityModel = gosnmp.Version3, "", gosnmp.UserSecurityModel
		switch {
		case t.Auth == "":
			g.MsgFlags = gosnmp.NoAuthNoPriv
		case t.Privacy == "":
			g.MsgFlags = gosnmp.AuthNoPriv
		default:
			g.MsgFlags = gosnmp.AuthPriv
		}
		g.SecurityParameters = &gosnmp.UsmSecurityParameters{
			UserName: t.Username, AuthenticationProtocol: auth[t.Auth], AuthenticationPassphrase: t.Secrets.Auth,
			PrivacyProtocol: privacy[t.Privacy], PrivacyPassphrase: t.Secrets.Privacy,
		}
	}
	if err := g.Connect(); err != nil {
		return nil, fmt.Errorf("%w: %w", metrics.ErrNoAnswer, err)
	}
	return &session{g}, nil
}

func (s *session) explain(err error) error {
	for _, refused := range []error{gosnmp.ErrUnknownUsername, gosnmp.ErrWrongDigest, gosnmp.ErrDecryption, gosnmp.ErrUnknownSecurityLevel} {
		if errors.Is(err, refused) {
			return fmt.Errorf("%w: %w", metrics.ErrRefused, err)
		}
	}
	if strings.Contains(err.Error(), "not authentic") {
		return fmt.Errorf("%w: %w", metrics.ErrRefused, err)
	}
	// A closed port comes back as a refused connection.
	if errors.Is(err, gosnmp.ErrMaxRetriesExceeded) || errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "refused") || strings.Contains(err.Error(), "timeout") {
		if s.Version == gosnmp.Version3 { // silence is also how some answer to a wrong password
			return fmt.Errorf("%w: %w", metrics.ErrSilentV3, err)
		}
		return fmt.Errorf("%w: %w", metrics.ErrNoAnswer, err)
	}
	return err
}

func missing(p gosnmp.SnmpPDU) bool {
	return p.Type == gosnmp.NoSuchObject || p.Type == gosnmp.NoSuchInstance || p.Type == gosnmp.EndOfMibView || p.Type == gosnmp.Null || p.Value == nil
}

// get returns only what exists.
func (s *session) get(oids ...string) (map[string]gosnmp.SnmpPDU, error) {
	out := make(map[string]gosnmp.SnmpPDU, len(oids))
	for len(oids) > 0 {
		n := min(len(oids), perGet)
		if s.Version == gosnmp.Version1 {
			n = 1 // in version 1, one missing value refuses the whole packet
		}
		answer, err := s.Get(oids[:n])
		if err != nil {
			return nil, s.explain(err)
		}
		if answer.Error == gosnmp.TooBig && n > 1 {
			half, err := s.get(oids[:n/2]...)
			if err != nil {
				return nil, err
			}
			rest, err := s.get(oids[n/2 : n]...)
			if err != nil {
				return nil, err
			}
			for _, m := range []map[string]gosnmp.SnmpPDU{half, rest} {
				for k, v := range m {
					out[k] = v
				}
			}
		} else if answer.Error == gosnmp.NoError {
			for _, v := range answer.Variables {
				if !missing(v) {
					out[v.Name] = v
				}
			}
		}
		oids = oids[n:]
	}
	return out, nil
}

// walk returns a column of a table by index. A table that does not exist is empty.
func (s *session) walk(oid string) (map[string]gosnmp.SnmpPDU, error) {
	var list []gosnmp.SnmpPDU
	var err error
	if s.Version == gosnmp.Version1 {
		list, err = s.WalkAll(oid)
	} else {
		list, err = s.BulkWalkAll(oid)
	}
	if err != nil {
		return nil, s.explain(err)
	}
	out := make(map[string]gosnmp.SnmpPDU, len(list))
	for _, v := range list {
		if index, ok := strings.CutPrefix(v.Name, oid+"."); ok && !missing(v) {
			out[index] = v
		}
	}
	return out, nil
}

// columns reads some columns of the chosen ports. Asking for each one is lighter than going
// through the whole table, which in a PPPoE server has thousands of customers.
func (s *session) columns(ports []metrics.Port, columns ...string) (map[string]map[string]gosnmp.SnmpPDU, error) {
	out := make(map[string]map[string]gosnmp.SnmpPDU, len(columns))
	if s.Version == gosnmp.Version1 {
		for _, c := range columns {
			list, err := s.walk(c)
			if err != nil {
				return nil, err
			}
			out[c] = list
		}
		return out, nil
	}
	oids := make([]string, 0, len(ports)*len(columns))
	for _, p := range ports {
		for _, c := range columns {
			oids = append(oids, c+"."+strconv.Itoa(p.Index))
		}
	}
	got, err := s.get(oids...)
	if err != nil {
		return nil, err
	}
	for _, c := range columns {
		out[c] = map[string]gosnmp.SnmpPDU{}
	}
	for _, p := range ports {
		index := strconv.Itoa(p.Index)
		for _, c := range columns {
			if v, ok := got[c+"."+index]; ok {
				out[c][index] = v
			}
		}
	}
	return out, nil
}

func text(p gosnmp.SnmpPDU) string {
	switch v := p.Value.(type) {
	case []byte:
		return strings.TrimRight(string(v), "\x00")
	case string:
		return v
	}
	return ""
}

func number(p gosnmp.SnmpPDU) (float64, bool) {
	if missing(p) {
		return 0, false
	}
	switch p.Type {
	case gosnmp.Integer, gosnmp.Gauge32, gosnmp.Counter32, gosnmp.Counter64, gosnmp.TimeTicks, gosnmp.Uinteger32:
		f, _ := gosnmp.ToBigInt(p.Value).Float64()
		return f, true
	case gosnmp.OctetString: // some brands send numbers as text
		f, err := strconv.ParseFloat(strings.TrimSpace(text(p)), 64)
		return f, err == nil
	}
	return 0, false
}

func counter(p gosnmp.SnmpPDU) uint64 {
	if missing(p) {
		return 0
	}
	return gosnmp.ToBigInt(p.Value).Uint64()
}

// Identify tells what the device is and which ports it has.
func (r Reader) Identify(ctx context.Context, t metrics.Target) (*metrics.Identity, error) {
	id, err := r.identify(ctx, t)
	// Old radios only speak version 1.
	if err != nil && errors.Is(err, metrics.ErrNoAnswer) && !t.V3 && ctx.Err() == nil {
		t.OnlyV1 = !t.OnlyV1
		if other, failed := r.identify(ctx, t); failed == nil {
			return other, nil
		}
	}
	return id, err
}

func (r Reader) identify(ctx context.Context, t metrics.Target) (*metrics.Identity, error) {
	s, err := r.open(ctx, t)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	system, err := s.get(sysDescr, sysObjectID)
	if err != nil {
		return nil, err
	}
	object, _ := system[sysObjectID].Value.(string)
	id := &metrics.Identity{OnlyV1: t.OnlyV1, About: text(system[sysDescr])}
	if id.Brand, err = s.brand(object, id); err != nil {
		return nil, err
	}
	if id.Ports, err = s.ports(id.Brand); err != nil {
		return nil, err
	}
	return id, nil
}

// Ports that say nothing to a person. Names between <> are the customers of a PPPoE server.
var hidden = map[string][]string{
	"":        {"<", "lo"},
	"juniper": {"lsi", "dsc", "pime", "pimd", "tap", "gre", "ipip", "mtun", "pfe-", "pfh-", "pip", "cbp", "demux", "esi", "jsrv", "fti", "rbeb", "vtep", "em", "bme", "jsv", "."},
	"cisco":   {"Null", "VoIP-Null", "unrouted"},
	"huawei":  {"NULL", "InLoop", "Console", "Aux", "Virtual-Template"},
}

func noise(brand, name string, kind float64) bool {
	if kind == 24 || name == "" { // loopback
		return true
	}
	for _, p := range hidden[""] {
		if p == "<" && strings.HasPrefix(name, p) || name == p {
			return true
		}
	}
	for _, p := range hidden[brand] {
		if brand != "" && strings.HasPrefix(name, p) {
			return true
		}
	}
	// Units that Junos creates by itself.
	return brand == "juniper" && (strings.HasSuffix(name, ".32767") || strings.HasSuffix(name, ".16386"))
}

func (s *session) ports(brand string) ([]metrics.Port, error) {
	names, err := s.walk(ifName)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		if names, err = s.walk(ifDescr); err != nil {
			return nil, err
		}
	}
	kinds, err := s.walk(ifType)
	if err != nil {
		return nil, err
	}
	ports := make([]metrics.Port, 0, len(names))
	for index, n := range names {
		i, err := strconv.Atoi(index)
		kind, _ := number(kinds[index])
		if err == nil && !noise(brand, text(n), kind) {
			ports = append(ports, metrics.Port{Index: i, Name: text(n)})
		}
	}
	sortPorts(ports)
	ports = ports[:min(len(ports), mostPorts)]
	about, err := s.columns(ports, ifHighSpeed, ifSpeed, ifAlias, ifHCInOctets)
	if err != nil {
		return nil, err
	}
	for i := range ports {
		index := strconv.Itoa(ports[i].Index)
		ports[i].Alias = text(about[ifAlias][index])
		_, ports[i].Wide = about[ifHCInOctets][index]
		if v, ok := number(about[ifHighSpeed][index]); ok && v > 0 {
			ports[i].SpeedMbps = int64(v)
		} else if v, ok := number(about[ifSpeed][index]); ok {
			ports[i].SpeedMbps = int64(v / 1e6)
		}
	}
	return ports, nil
}

// Read gets the counters of the ports and, when asked, the sensors.
func (r Reader) Read(ctx context.Context, t metrics.Target, id *metrics.Identity, sensors bool) (*metrics.Reading, error) {
	s, err := r.open(ctx, t)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	up, err := s.get(sysUpTime)
	if err != nil {
		return nil, err
	}
	ticks, _ := number(up[sysUpTime])
	out := &metrics.Reading{At: time.Now(), Uptime: time.Duration(ticks) * 10 * time.Millisecond, Ports: append([]metrics.Port(nil), id.Ports...)}
	wanted := []string{ifOperStatus, ifHCInOctets, ifHCOutOctets, ifInErrors, ifOutErrors}
	for _, p := range id.Ports {
		if !p.Wide {
			wanted = append(wanted, ifInOctets, ifOutOctets)
			break
		}
	}
	got, err := s.columns(id.Ports, wanted...)
	if err != nil {
		return nil, err
	}
	kept := out.Ports[:0]
	for _, p := range out.Ports {
		index := strconv.Itoa(p.Index)
		in, output := ifInOctets, ifOutOctets
		if p.Wide {
			in, output = ifHCInOctets, ifHCOutOctets
		}
		status, ok := number(got[ifOperStatus][index])
		if !ok {
			continue // the port is gone
		}
		p.Up = status == 1 || status == 4 || status == 5 // some never tell, or wait for the other end
		p.In, p.Out = counter(got[in][index]), counter(got[output][index])
		p.Errors = uint32(counter(got[ifInErrors][index]) + counter(got[ifOutErrors][index])) //nolint:gosec // counters of 32 bits
		kept = append(kept, p)
	}
	out.Ports = kept
	if sensors {
		if out.Values, err = s.sensors(id); err != nil {
			return nil, err
		}
	}
	return out, nil
}
