package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"mimic/internal/network/backup/importtext"
	"mimic/internal/network/redact"
)

func TestSyntheticExports(t *testing.T) {
	files, err := filepath.Glob("../testdata/*/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatal("missing synthetic exports", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			base := strings.TrimSuffix(file, ".txt")
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			golden, err := os.ReadFile(base + ".secrets.json")
			if err != nil {
				t.Fatal(err)
			}
			var want struct {
				Secrets []string `json:"secrets"`
				Public  []string `json:"not_secrets"`
			}
			if err := json.Unmarshal(golden, &want); err != nil {
				t.Fatal(err)
			}
			text, err := importtext.Normalize(file, raw, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			lines := cleanLines(text)
			engine := redact.New([]byte("fixture"))
			got := engine.Apply(lines, nil)
			if len(got.Lines) != len(lines) || !reflect.DeepEqual(got, engine.Apply(got.Lines, nil)) {
				t.Fatal("line count or idempotence")
			}
			masked := strings.Join(got.Lines, "\n")
			joined := regexp.MustCompile(`\\\n[ \t]*`).ReplaceAllString(masked, "")
			for i, secret := range want.Secrets {
				if strings.Contains(masked, secret) || strings.Contains(joined, secret) {
					t.Errorf("secret %d survived", i+1)
				}
			}
			for i, public := range want.Public {
				if !strings.Contains(masked, public) {
					t.Errorf("public value %d removed", i+1)
				}
			}
			d := identify(masked)
			if d.hostname != filepath.Base(base) {
				t.Errorf("hostname not recognized")
			}
			dir := filepath.Base(filepath.Dir(file))
			wantVendor := map[string]string{"huawei_switch": "huawei", "huawei_vrp": "huawei", "huawei_olt": "huawei_olt", "mikrotik_v6": "mikrotik", "mikrotik_v7": "mikrotik"}[dir]
			if d.vendor != wantVendor {
				t.Errorf("vendor %q", d.vendor)
			}
			if len(got.Suspicions) > 0 {
				t.Errorf("unexpected warnings: %v", got.Suspicions)
			}
		})
	}
}
