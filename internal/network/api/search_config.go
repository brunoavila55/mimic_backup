package httpapi

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

const (
	configHitsPerDevice = 3
	configHitDevices    = 50
	configHitRunes      = 300
)

type configLineJSON struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
}

type configHitJSON struct {
	Device   deviceRefJSON    `json:"device"`
	BackupID int64            `json:"backup_id"`
	Total    int              `json:"total"` // lines found, of which only the first are in Lines
	Lines    []configLineJSON `json:"lines"`
}

// searchConfig finds a text in the latest configuration of each device. Passwords are already masked there,
// so searching for one never confirms it.
func (s *Server) searchConfig(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if n := utf8.RuneCountInString(q); n < 3 || n > 200 {
		writeError(w, http.StatusUnprocessableEntity, "busca_curta", "Escreva de 3 a 200 letras ou números para procurar nas configurações.")
		return
	}
	rows, err := s.Q.SearchConfigurations(r.Context(), likePattern(q))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	lower := strings.ToLower(q)
	items := make([]configHitJSON, 0, min(len(rows), configHitDevices))
	for _, row := range rows[:min(len(rows), configHitDevices)] {
		hit := configHitJSON{Device: deviceRefJSON{ID: row.ID, Name: row.Name, Role: row.Role, Vendor: row.Vendor}, BackupID: row.BackupID}
		number := 0
		for line := range strings.Lines(row.MaskedText) {
			number++
			at := strings.Index(strings.ToLower(line), lower)
			if at < 0 {
				continue
			}
			hit.Total++
			if len(hit.Lines) < configHitsPerDevice {
				hit.Lines = append(hit.Lines, configLineJSON{Number: number, Text: around(strings.TrimRight(line, "\r\n"), at)})
			}
		}
		if hit.Total > 0 {
			items = append(items, hit)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "devices": len(rows)})
}

// around cuts a long line near what was found. Some certificates have thousands of characters in one line.
func around(line string, at int) string {
	if utf8.RuneCountInString(line) <= configHitRunes {
		return line
	}
	runes := []rune(line)
	from := max(0, utf8.RuneCountInString(line[:min(at, len(line))])-40)
	return "…" + string(runes[from:min(len(runes), from+configHitRunes)])
}
