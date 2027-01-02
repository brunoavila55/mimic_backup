// Package ping sends one ICMP echo to many addresses at once.
package ping

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// ErrDenied means that this machine does not let Mimic send pings.
var ErrDenied = errors.New("the system does not allow ICMP for this user")

const (
	wait  = 2 * time.Second      // for an answer
	pause = 2 * time.Millisecond // between sends, so a small link does not get a burst
	most  = 60000                // the sequence number has 16 bits
)

// Sweep returns how long each address took. The ones that did not answer are missing from the map.
func Sweep(ctx context.Context, addrs []netip.Addr) (map[netip.Addr]time.Duration, error) {
	var v4, v6 []netip.Addr
	seen := map[netip.Addr]bool{}
	for _, a := range addrs {
		a = a.Unmap()
		switch {
		case seen[a] || !a.IsValid():
		case a.Is4():
			v4 = append(v4, a)
		default:
			v6 = append(v6, a)
		}
		seen[a] = true
	}
	answers := make(map[netip.Addr]time.Duration, len(seen))
	err4 := sweep(ctx, v4, "udp4", "ip4:icmp", "0.0.0.0", ipv4.ICMPTypeEcho, ipv4.ICMPTypeEchoReply, 1, answers)
	err6 := sweep(ctx, v6, "udp6", "ip6:ipv6-icmp", "::", ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply, 58, answers)
	return answers, errors.Join(err4, err6)
}

func sweep(ctx context.Context, addrs []netip.Addr, free, raw, local string, echo, reply icmp.Type, protocol int, answers map[netip.Addr]time.Duration) error {
	if len(addrs) == 0 {
		return nil
	}
	if len(addrs) > most {
		return fmt.Errorf("%d addresses are too many for one sweep", len(addrs))
	}
	// Linux lets the groups of net.ipv4.ping_group_range send pings. Elsewhere it needs administrator rights.
	unprivileged := true
	conn, err := icmp.ListenPacket(free, local)
	if err != nil {
		unprivileged = false
		if conn, err = icmp.ListenPacket(raw, local); err != nil {
			return fmt.Errorf("%w: %w", ErrDenied, err)
		}
	}
	defer conn.Close()

	// The nonce tells these answers from the ones of another sweep or program.
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	var mu sync.Mutex
	sent := make([]time.Time, len(addrs))

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 1500)
		for left := len(addrs); left > 0; {
			n, from, err := conn.ReadFrom(buf)
			now := time.Now()
			if err != nil {
				var timeout net.Error
				if errors.As(err, &timeout) && timeout.Timeout() || errors.Is(err, net.ErrClosed) {
					return
				}
				continue // an error about one address, such as a refused one
			}
			m, err := icmp.ParseMessage(protocol, buf[:n])
			if err != nil || m.Type != reply {
				continue
			}
			body, ok := m.Body.(*icmp.Echo)
			if !ok || string(body.Data) != string(nonce) || body.Seq < 0 || body.Seq >= len(addrs) {
				continue
			}
			to := addrs[body.Seq]
			mu.Lock()
			if _, again := answers[to]; !again && address(from) == to.WithZone("") {
				answers[to] = now.Sub(sent[body.Seq])
				left--
			}
			mu.Unlock()
		}
	}()

	for i, a := range addrs {
		packet, err := (&icmp.Message{Type: echo, Body: &icmp.Echo{ID: 1, Seq: i, Data: nonce}}).Marshal(nil)
		if err != nil {
			break
		}
		var to net.Addr = &net.IPAddr{IP: a.AsSlice(), Zone: a.Zone()}
		if unprivileged {
			to = &net.UDPAddr{IP: a.AsSlice(), Zone: a.Zone()}
		}
		mu.Lock()
		sent[i] = time.Now()
		mu.Unlock()
		_, _ = conn.WriteTo(packet, to) // without a route it is the same as no answer
		select {
		case <-ctx.Done():
			conn.Close()
			<-done
			return ctx.Err()
		case <-time.After(pause):
		}
	}
	_ = conn.SetReadDeadline(time.Now().Add(wait))
	<-done
	return ctx.Err()
}

func address(a net.Addr) netip.Addr {
	var ip net.IP
	switch v := a.(type) {
	case *net.UDPAddr:
		ip = v.IP
	case *net.IPAddr:
		ip = v.IP
	}
	addr, _ := netip.AddrFromSlice(ip)
	return addr.Unmap()
}
