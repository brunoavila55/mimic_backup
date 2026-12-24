package handlers

import (
	"os"
	"strings"
	"testing"

	"github.com/gofiber/template/html/v2"
)

func TestTemplatesParse(t *testing.T) {
	engine := html.New("../../templates", ".html")
	engine.AddFunc("AppVersion", func() string {
		return "test"
	})
	engine.AddFunc("label", Label)
	engine.AddFunc("AssetVersion", func(string) string {
		return "test-asset"
	})
	engine.AddFunc("seq", func(start, end int) []int {
		values := make([]int, end-start+1)
		for i := range values {
			values[i] = start + i
		}
		return values
	})
	engine.AddFunc("deref", func(p *uint) uint {
		if p == nil {
			return 0
		}
		return *p
	})
	engine.AddFunc("split", strings.Split)
	engine.AddFunc("trimSpace", strings.TrimSpace)

	if err := engine.Load(); err != nil {
		t.Fatalf("templates failed to parse: %v", err)
	}
}

func TestNodeFormPatternsSupportUnicodeAndVFlag(t *testing.T) {
	raw, err := os.ReadFile("../../templates/node_form.html")
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	for _, want := range []string{
		`pattern="[\p{L}\p{M}\p{N} _.\-]+"`,
		`pattern="[\p{L}\p{M}\p{N},;\| _.\-]+"`,
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("node_form.html missing Unicode v-flag pattern %s", want)
		}
	}
}
