package ipam

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"mimic/internal/network/audit"
	"mimic/internal/network/store"
	"mimic/internal/network/topology"
)

// Organize looks for links between the devices, in the background. It says false when it
// is already running.
func (s *Service) Organize(act audit.Actor) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job.Running {
		return false
	}
	s.job = Job{Running: true, Step: "Lendo os backups"}
	s.done.Go(func() {
		ctx, cancel := context.WithTimeout(s.ctx, time.Hour)
		defer cancel()
		err := s.organize(ctx, act)
		s.update(func(j *Job) {
			now := time.Now()
			j.Running, j.Step, j.FinishedAt = false, "", &now
			if err != nil {
				j.Error = "Não foi possível terminar. Tente de novo."
				slog.Error("organize network", "error", err)
			}
		})
	})
	return true
}

func (s *Service) organize(ctx context.Context, act audit.Actor) error {
	devices, err := s.load(ctx)
	if err != nil {
		return err
	}
	links, err := topology.New(s.db).Suggest(ctx, act, releasedPorts(devices))
	if err != nil {
		return err
	}
	s.update(func(j *Job) { j.Links = links })
	return nil
}

// Short keeps one line of printable text.
func Short(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, s)
	r := []rune(strings.Join(strings.Fields(s), " "))
	return strings.TrimSpace(string(r[:min(len(r), limit)]))
}

// --- asking for a backup in plain words ---

// Answer has the devices the text talks about. More than one means the person has to choose.
type Answer struct {
	Devices []AnswerDevice `json:"devices"`
}

// AnswerDevice is a device and its last collected file, when Mimic collects it.
type AnswerDevice struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	OriginalID  *int64     `json:"original_id"`
	CollectedAt *time.Time `json:"collected_at"`
}

const maxAnswers = 8

// words folds the text and separates letters from numbers: "OLT-FAXINAL01" is olt, faxinal, 1.
func words(s string) []string {
	s, _, _ = transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), strings.ToLower(s))
	var out []string
	var last rune
	for _, r := range s {
		switch letter, digit := unicode.IsLetter(r), unicode.IsDigit(r); {
		case !letter && !digit:
			last = 0
			continue
		case last != 0 && unicode.IsDigit(last) == digit:
			out[len(out)-1] += string(r)
		default:
			out = append(out, string(r))
		}
		last = r
	}
	for i, w := range out {
		if n := strings.TrimLeft(w, "0"); n != "" && unicode.IsDigit(rune(w[0])) {
			out[i] = n
		}
	}
	return out
}

func isNumber(w string) bool { return w[0] >= '0' && w[0] <= '9' }

// match finds the devices whose names share the most words with the text. A number alone is not enough.
func match(text string, devices []store.AskDevicesRow) []store.AskDevicesRow {
	asked := map[string]bool{}
	for _, w := range words(text) {
		if len(w) > 2 || isNumber(w) {
			asked[w] = true
		}
	}
	best := 0
	var out []store.AskDevicesRow
	for _, d := range devices {
		score, named := 0, false
		seen := map[string]bool{}
		for _, w := range words(d.Name + " " + d.Hostname) {
			if asked[w] && !seen[w] {
				seen[w] = true
				score++
				named = named || !isNumber(w)
			}
		}
		if !named || score < best {
			continue
		}
		if score > best {
			best, out = score, nil
		}
		out = append(out, d)
	}
	return out
}

// Ask finds the device a person asks for by the words of its name.
func (s *Service) Ask(ctx context.Context, text string) (Answer, error) {
	out := Answer{Devices: []AnswerDevice{}}
	text = Short(text, 300)
	if text == "" {
		return out, &Invalid{"Escreva qual backup você quer."}
	}
	devices, err := s.q.AskDevices(ctx)
	if err != nil {
		return out, err
	}
	found := match(text, devices)
	for _, d := range found[:min(len(found), maxAnswers)] {
		a := AnswerDevice{ID: d.ID, Name: d.Name}
		if d.OriginalID != 0 {
			a.OriginalID, a.CollectedAt = &d.OriginalID, &d.CollectedAt
		}
		out.Devices = append(out.Devices, a)
	}
	return out, nil
}
