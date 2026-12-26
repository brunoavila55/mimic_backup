package totp

import (
	"testing"
	"time"
)

// Vectors of RFC 6238, appendix B, cut to six digits.
func TestRFCVectors(t *testing.T) {
	secret := encoding.EncodeToString([]byte("12345678901234567890"))
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if step, ok := Verify(secret, want, time.Unix(at, 0)); !ok || step != at/period {
			t.Errorf("%d: code %s refused", at, want)
		}
		if _, ok := Verify(secret, want, time.Unix(at+90, 0)); ok {
			t.Errorf("%d: old code accepted", at)
		}
	}
	for _, bad := range []string{"", "28708", "2870822", "abcdef"} {
		if _, ok := Verify(secret, bad, time.Unix(59, 0)); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, ok := Verify("", "000000", time.Unix(59, 0)); ok {
		t.Error("empty secret accepted")
	}
}
