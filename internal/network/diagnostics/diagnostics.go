// Package diagnostics answers, on request, how a device is now: its log and state. Who enters
// the device is Mimic, through Device. This package only masks what came back, and stores nothing.
package diagnostics

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"mimic/internal/network/backup"
	"mimic/internal/network/redact"
)

// Result is the answer of the device to one query, or why there is none.
type Result struct {
	Kind, Text, Error string
	Partial           bool // cut by size or time
}

// Refusal is a reason that is safe to show.
type Refusal string

func (e Refusal) Error() string { return string(e) }

// Device is how Mimic enters a node, only to read. Expected failures come as a Refusal.
type Device struct {
	// Collect runs fixed queries.
	Collect func(ctx context.Context, nodeID int64, kinds []string, address, iface string) ([]Result, error)
	// Check refuses commands that do more than read, without entering. It returns them as they will run.
	Check func(ctx context.Context, nodeID int64, commands []string) ([]string, error)
	// Query checks the commands again, confirms that the user only reads and runs them. Kind is
	// the command. Without commands, it only confirms the user.
	Query func(ctx context.Context, nodeID int64, commands []string) ([]Result, error)
}

// Request chooses queries. The filters are only for the log.
type Request struct {
	Kinds              []string
	Address, Interface string
	Text, Topic        string
	Since, Until       *time.Time
}

// Answer is masked. Lines of the log go from the oldest to the newest.
type Answer struct {
	Kind    string
	Lines   []string
	Error   string
	Partial bool
}

const (
	withheld = "[linha retida: pode conter senha]"
	maxLine  = 2000 // characters
)

// Service asks and masks.
type Service struct {
	backups *backup.Service
	device  Device
}

// New creates a Service.
func New(backups *backup.Service, device Device) *Service { return &Service{backups, device} }

type masker func([]string) redact.Result

// Run enters the device once and returns one answer for each kind.
func (s *Service) Run(ctx context.Context, nodeID int64, in Request) ([]Answer, error) {
	kinds := slices.Clone(in.Kinds)
	clockOnly := false
	if i := slices.Index(kinds, "log"); i >= 0 && !slices.Contains(kinds, "relogio") {
		// Right after the log, because its lines of today have no date.
		kinds, clockOnly = slices.Insert(kinds, i+1, "relogio"), true
	}
	results, err := s.device.Collect(ctx, nodeID, kinds, in.Address, in.Interface)
	if err != nil {
		return nil, err
	}
	mask, err := s.backups.Masker(ctx)
	if err != nil {
		return nil, err
	}
	clock := time.Now()
	for _, r := range results {
		if r.Kind == "relogio" {
			clock = deviceClock(r.Text, clock)
		}
	}
	answers := []Answer{}
	for _, r := range results {
		if r.Kind == "relogio" && clockOnly {
			continue
		}
		a := Answer{Kind: r.Kind, Lines: []string{}, Error: r.Error}
		text := strings.TrimRight(strings.ReplaceAll(r.Text, "\r", ""), " \n")
		switch {
		case r.Error != "" || text == "":
		case r.Kind == "log":
			entries := parseLog(text, clock)
			if len(entries) == 0 {
				a.Error = "O formato do log deste equipamento não foi reconhecido."
			}
			a.Lines = logLines(entries, in, mask)
		default:
			a.Lines = maskLines(strings.Split(text, "\n"), mask)
		}
		answers = append(answers, a)
	}
	return answers, nil
}

// Check refuses commands that do more than read.
func (s *Service) Check(ctx context.Context, nodeID int64, commands []string) ([]string, error) {
	return s.device.Check(ctx, nodeID, commands)
}

// Confirm enters the device only to see that its user cannot change anything.
func (s *Service) Confirm(ctx context.Context, nodeID int64) error {
	_, err := s.device.Query(ctx, nodeID, nil)
	return err
}

// Query enters the device once and returns one answer for each command.
func (s *Service) Query(ctx context.Context, nodeID int64, commands []string) ([]Answer, error) {
	results, err := s.device.Query(ctx, nodeID, commands)
	if err != nil {
		return nil, err
	}
	mask, err := s.backups.Masker(ctx)
	if err != nil {
		return nil, err
	}
	answers := make([]Answer, len(results))
	for i, r := range results {
		answers[i] = Answer{Kind: r.Kind, Lines: []string{}, Partial: r.Partial}
		if r.Error != "" {
			answers[i].Error = strings.Join(maskLines(strings.Split(r.Error, "\n"), mask), " ")
		} else if text := strings.TrimRight(strings.ReplaceAll(r.Text, "\r", ""), " \n"); text != "" {
			answers[i].Lines = maskLines(strings.Split(text, "\n"), mask)
		}
	}
	return answers, nil
}

// Hide masks a text written by an AI before it is stored, such as a refused command.
func (s *Service) Hide(ctx context.Context, text string) (string, error) {
	mask, err := s.backups.Masker(ctx)
	if err != nil {
		return "", err
	}
	return strings.Join(maskLines(strings.Split(text, "\n"), mask), " "), nil
}

// HideEach masks each text in its place, as the comments that people write in a device.
func (s *Service) HideEach(ctx context.Context, texts []string) error {
	mask, err := s.backups.Masker(ctx)
	if err != nil {
		return err
	}
	for i, t := range texts {
		if t != "" {
			texts[i] = strings.TrimPrefix(strings.Join(maskLines([]string{"comment: " + t}, mask), " "), "comment: ")
		}
	}
	return nil
}

// People sometimes type the password in the field of the user.
var failedLogin = regexp.MustCompile(`(?i)(login failure for user )(.*?)( from \S+(?: via \S+)?| via \S+)?$`)

func logLines(entries []entry, in Request, mask masker) []string {
	lines := []string{}
	for _, e := range entries {
		if in.Since != nil && e.at.Before(*in.Since) || in.Until != nil && e.at.After(*in.Until) ||
			in.Topic != "" && !slices.Contains(strings.Split(e.topics, ","), strings.ToLower(in.Topic)) {
			continue
		}
		message := e.message
		if m := failedLogin.FindStringSubmatch(message); m != nil {
			message = m[1] + "[usuário oculto]" + m[3]
		}
		// One at a time, so a line can never change how another one is masked.
		r := mask([]string{message})
		message = r.Lines[0]
		if len(r.Suspicions) > 0 || e.wrapped && len(r.Masks) > 0 { // the break may be inside the password
			message = withheld
		}
		// The search sees only the masked text, or it could be used to guess a password.
		if strings.Contains(strings.ToLower(message), strings.ToLower(in.Text)) {
			lines = append(lines, e.at.Format(time.RFC3339)+" "+e.topics+" "+shorten(message))
		}
	}
	return lines
}

func maskLines(lines []string, mask masker) []string {
	for i, line := range lines {
		// RouterOS shows a comment after ";;;". Written this way, the rules for free text apply.
		lines[i] = strings.Replace(line, ";;; ", "comment: ", 1)
	}
	r := mask(lines)
	for _, span := range r.Suspicions {
		r.Lines[span.Line-1] = withheld
	}
	for i, line := range r.Lines {
		r.Lines[i] = shorten(line)
	}
	return r.Lines
}

func shorten(s string) string {
	if r := []rune(s); len(r) > maxLine {
		return string(r[:maxLine]) + "…"
	}
	return s
}
