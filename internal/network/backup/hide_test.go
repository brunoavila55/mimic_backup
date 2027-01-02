package backup

import (
	"strings"
	"testing"

	"mimic/internal/network/testdb"
)

func TestHide(t *testing.T) {
	s := New(testdb.New(t), make([]byte, 32), []byte(strings.Repeat("k", 32)), 1<<20)
	hide := func(text string) string {
		t.Helper()
		got, err := s.Hide(t.Context(), text)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// The terminal leaves \r before the \n, also in the middle of a broken password.
	got := hide("/ppp secret\r\nadd name=cliente password=S3nh4\\\r\n    -Longa profile=default\r\n/system identity\r\nset name=POP\r\n")
	if strings.Contains(got, "S3nh4") || strings.Contains(got, "-Longa") || !strings.Contains(got, "set name=POP") || !strings.Contains(got, "[SEGREDO:senha:") {
		t.Errorf("got %q", got)
	}
	if a, b := hide("add password=uma\n"), hide("add password=outra\n"); a == b {
		t.Error("a changed password must still show as a change")
	}
	suspect := "wan-cfg index 1 type pppoe usuario clara123\nvlan 10\n"
	if got := hide(suspect); strings.Contains(got, "clara123") || !strings.Contains(got, "vlan 10") {
		t.Errorf("got %q", got)
	}
	if hide(" \n") != "" {
		t.Error("an empty configuration stays empty")
	}
	if got, err := s.Hide(t.Context(), "password=S3nh4\x00\x01"); err == nil || got != "" {
		t.Errorf("text that cannot be cleaned was shown: %q", got)
	}
}
