package backup

import (
	"context"
	"strings"

	"mimic/internal/network/backup/importtext"
)

const withheldLine = "[linha oculta: pode ter uma senha]"

// Hide returns a configuration without its secrets, for a person who may not see them. It uses the same
// cleaning and rules as the files for the AI, and removes the whole line when a secret may be left.
// A text that cannot be cleaned is an error, never the original.
func (s *Service) Hide(ctx context.Context, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	clean, err := importtext.Normalize("config.txt", []byte(text), int64(len(text)))
	if err != nil {
		return "", err
	}
	mask, err := s.Masker(ctx)
	if err != nil {
		return "", err
	}
	r := mask(cleanLines(clean))
	for _, span := range r.Suspicions {
		r.Lines[span.Line-1] = withheldLine
	}
	return strings.Join(r.Lines, "\n"), nil
}
