package vendors

import (
	"strings"
	"testing"
)

func TestMikroTikReadsFactsBeforeNormalizing(t *testing.T) {
	raw := "# 2026-12-24 03:00:00 by RouterOS 7.15.3\r\n# software id = ABCD-1234\r\n#\r\n# model = CCR2004-1G-12S+2XS\r\n# serial number = HFX000EXAMPLE\r\n/interface bridge\r\nadd name=lan\r\n"
	d := &MikroTikDriver{}
	if got, want := d.ReadFacts(raw), (Facts{"CCR2004-1G-12S+2XS", "7.15.3", "HFX000EXAMPLE"}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if n := d.NormalizeConfig(raw); strings.Contains(n, "RouterOS") || strings.Contains(n, "HFX000EXAMPLE") {
		t.Fatalf("the header must stay out of the saved text: %q", n)
	}
	if got := d.ReadFacts("/interface bridge"); got != (Facts{}) {
		t.Fatalf("invented facts: %+v", got)
	}
}
