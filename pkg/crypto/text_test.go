package crypto

import (
	"strings"
	"testing"
)

func TestSealedText(t *testing.T) {
	t.Setenv("SECRET_KEY", strings.Repeat("t", 32))
	text := strings.Repeat("/ppp secret add name=cliente password=S3nh4\n", 500) + "ação"
	a, err := SealText(text)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := SealText(text); a == b {
		t.Error("the same text must not be sealed twice the same way")
	}
	if !strings.HasPrefix(a, SealedPrefix) || strings.Contains(a, "S3nh4") || len(a) > len(text)/4 {
		t.Errorf("not sealed and compressed: %d bytes from %d", len(a), len(text))
	}
	for stored, want := range map[string]string{a: text, "": "", "/system identity": "/system identity"} {
		if got, err := OpenText(stored); err != nil || got != want {
			t.Errorf("open %.20q: %.20q, %v", stored, got, err)
		}
	}
	if got, err := OpenText(a[:len(a)-8] + "AAAAAAA="); err == nil {
		t.Errorf("changed text was accepted: %.20q", got)
	}
}
