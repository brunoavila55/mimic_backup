package ping

import (
	"errors"
	"net/netip"
	"testing"
)

func TestSweep(t *testing.T) {
	up, down := netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("240.0.0.1")
	got, err := Sweep(t.Context(), []netip.Addr{up, down, up, netip.MustParseAddr("::ffff:127.0.0.2")})
	if errors.Is(err, ErrDenied) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := got[up]; !ok || d <= 0 {
		t.Errorf("no answer from this machine: %v", got)
	}
	if _, ok := got[netip.MustParseAddr("127.0.0.2")]; !ok {
		t.Errorf("no answer from the mapped address: %v", got)
	}
	if _, ok := got[down]; ok {
		t.Error("a reserved address answered")
	}
}
