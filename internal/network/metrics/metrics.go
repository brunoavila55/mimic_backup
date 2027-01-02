// Package metrics keeps what devices measure, such as traffic, processor and signal, for the charts
// and the maps. It decides what to read and when. The reading itself is lent by Mimic.
package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"mimic/internal/network/store"
	"mimic/pkg/crypto"
)

// Kinds of values. Traffic is in bits per second and power in dBm.
const (
	In          = "entrada"
	Out         = "saida"
	Errors      = "erros" // packets with error since the last reading
	CPU         = "cpu"
	Memory      = "memoria"
	Temperature = "temperatura"
	Voltage     = "tensao"
	Power       = "potencia"
	Signal      = "sinal"
	Noise       = "ruido"
	Quality     = "ccq"
	AirMax      = "airmax"
	Clients     = "clientes" //nolint:misspell // Portuguese
	TxRate      = "taxa_tx"
	RxRate      = "taxa_rx"
	OpticalRx   = "optica_rx"
	OpticalTx   = "optica_tx"
)

// Problems that a person can solve. The text goes to the screen.
var (
	ErrNoAnswer  = errors.New("O equipamento não respondeu ao SNMP. Confira o IP, a comunidade e se ele aceita pedidos do servidor do Mimic.")                //nolint:revive,staticcheck // shown to people
	ErrSilentV3  = errors.New("O equipamento não respondeu ao SNMPv3. Confira o IP, o usuário, as duas senhas e se ele aceita pedidos do servidor do Mimic.") //nolint:revive,staticcheck // shown to people
	ErrRefused   = errors.New("O equipamento recusou o usuário ou a senha do SNMPv3.")                                                                        //nolint:revive,staticcheck // shown to people
	ErrNoAddress = errors.New("Este equipamento não tem IP. Informe o IP para o SNMP.")                                                                       //nolint:revive,staticcheck // shown to people
	errOther     = errors.New("A resposta do SNMP veio com erro. O Mimic tenta de novo no próximo minuto.")                                                   //nolint:revive,staticcheck // shown to people
)

// Explain returns the known problem in err, whose text a person can read, or nil.
func Explain(err error) error {
	for _, known := range []error{ErrNoAnswer, ErrSilentV3, ErrRefused, ErrNoAddress, ErrZabbixSilent, ErrZabbixAddress, ErrZabbixCertificate, ErrZabbixToken, ErrZabbixRole, ErrZabbixVersion, ErrZabbixHost, ErrZabbixOld} {
		if errors.Is(err, known) {
			return known
		}
	}
	return nil
}

// Secrets of an access. They are stored encrypted, together.
type Secrets struct {
	Community string `json:"community,omitempty"`
	Auth      string `json:"auth,omitempty"`
	Privacy   string `json:"privacy,omitempty"`
}

// Seal encrypts the secrets with SECRET_KEY.
func (s Secrets) Seal() (string, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	return crypto.Encrypt(string(raw))
}

// OpenSecrets is the inverse of Seal.
func OpenSecrets(sealed string) (Secrets, error) {
	var s Secrets
	raw, err := crypto.Decrypt(sealed)
	if err != nil {
		return s, fmt.Errorf("decrypt access: %w", err)
	}
	return s, json.Unmarshal([]byte(raw), &s)
}

// Target is a device to read.
type Target struct {
	Address  string
	Port     uint16
	OnlyV1   bool // it did not answer to 2c
	V3       bool
	Username string
	Auth     string // md5, sha, sha256, sha512 or nothing
	Privacy  string // des, aes, aes256 or nothing
	Secrets
}

// Port is a network port. In, Out and Errors only grow, until they wrap or the device restarts.
type Port struct {
	Index     int
	Name      string
	Alias     string
	SpeedMbps int64
	Wide      bool // counters of 64 bits
	Up        bool
	In, Out   uint64 // bytes
	Errors    uint32
}

// Identity is what changes little in a device, so it is read a few times an hour.
type Identity struct {
	Brand  string
	About  string
	OnlyV1 bool
	Ports  []Port         // without counters
	Parts  map[int]string // names of boards, modules and sensors
}

// Value is one measure. Instance tells which part of the device it is about.
type Value struct {
	Kind     string
	Instance string
	Value    float64
}

// Reading is the state of the device at one moment.
type Reading struct {
	At     time.Time
	Uptime time.Duration
	Ports  []Port
	Values []Value
}

// Reader is the SNMP of Mimic. This package does not touch the network by itself.
type Reader interface {
	Identify(ctx context.Context, t Target) (*Identity, error)
	// Read gets the counters. Sensors can be slow in big devices, so they are read when asked for.
	Read(ctx context.Context, t Target, id *Identity, sensors bool) (*Reading, error)
}

func target(r store.MetricTargetsRow) (Target, error) {
	if r.Address == "" {
		return Target{}, ErrNoAddress
	}
	secrets, err := OpenSecrets(r.SecretsEncrypted)
	return Target{Address: r.Address, Port: uint16(r.Port), OnlyV1: r.OnlyV1, V3: r.V3, Username: r.Username, Auth: r.Auth, Privacy: r.Privacy, Secrets: secrets}, err //nolint:gosec // the table limits the port
}

type flow struct {
	in, out float64 // bits per second, -1 when unknown
	errors  float64
}

// flows compares two readings. A port is missing when nothing can be said about it.
func flows(before, now *Reading) map[string]flow {
	out := map[string]flow{}
	if before == nil || now.Uptime < before.Uptime { // it restarted, and the counters went back to zero
		return out
	}
	seconds := now.At.Sub(before.At).Seconds()
	if seconds < 1 {
		return out
	}
	old := make(map[string]Port, len(before.Ports))
	for _, p := range before.Ports {
		old[p.Name] = p
	}
	for _, p := range now.Ports {
		o, ok := old[p.Name]
		if !ok || o.Wide != p.Wide || o.Index != p.Index {
			continue
		}
		f := flow{in: rate(o.In, p.In, p, seconds), out: rate(o.Out, p.Out, p, seconds)}
		if p.Errors >= o.Errors {
			f.errors = float64(p.Errors - o.Errors)
		}
		out[p.Name] = f
	}
	return out
}

func rate(before, now uint64, p Port, seconds float64) float64 {
	if p.Wide {
		if now < before {
			return -1 // someone reset the counters
		}
		return float64(now-before) * 8 / seconds
	}
	r := float64(uint32(now)-uint32(before)) * 8 / seconds //nolint:gosec // 32 bits that wrap
	if p.SpeedMbps > 0 && r > float64(p.SpeedMbps)*1.2e6 {
		return -1 // a reset, which looks like a wrap
	}
	return r
}

func good(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && math.Abs(v) < 1e15 }
