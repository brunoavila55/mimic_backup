// Package importtext validates and normalizes configuration exports before masking.
package importtext

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Rejection is the reason a file is refused. Its value is the API error code.
type Rejection string

// Reasons to refuse a file.
const (
	Binary   Rejection = "arquivo_binario"
	MikroTik Rejection = "backup_mikrotik"
	Empty    Rejection = "arquivo_vazio"
	TooLarge Rejection = "muito_grande"
)

func (r Rejection) Error() string {
	switch r {
	case MikroTik:
		return "Arquivo .backup do MikroTik. Gere o texto com /export file=nome e envie o arquivo de texto."
	case Empty:
		return "O arquivo está vazio. Confira a exportação."
	case TooLarge:
		return "O arquivo ultrapassa o limite de envio."
	default:
		return "Arquivo binário ou codificação inválida. Envie texto em UTF-8 ou Windows-1252."
	}
}

var (
	terminal = regexp.MustCompile("\x1b" + `\[[0-?]*[ -/]*[@-~]`)
	// Inline prompts require evidence of a terminal overwrite. The same
	// words in a comment or quoted value are configuration content.
	pagerOverwrite = regexp.MustCompile(`(?i)----[ \t]*More[ \t]*----(?:[ \t]*(?:\x08|\x1b\[42D)[ \t]*)+`)
	pagerLine      = regexp.MustCompile(`(?im)^[ \t]*----[ \t]*More[ \t]*----[ \t]*$`)
)

func routerOS(data []byte) bool {
	if len(data) >= 4 {
		switch binary.LittleEndian.Uint32(data) {
		case 0xb1a1ac88, 0x7291a8ef, 0x7391a8ef:
			return true
		}
	}
	return false
}

// Normalize preserves blank lines, indentation and the final newline.
// The caller must also limit the HTTP request body before buffering it.
func Normalize(filename string, data []byte, maxBytes int64) (string, error) {
	if int64(len(data)) > maxBytes {
		return "", TooLarge
	}
	if strings.EqualFold(filepath.Ext(filename), ".backup") || routerOS(data) {
		return "", MikroTik
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if bytes.IndexByte(data, 0) >= 0 {
		return "", Binary
	}
	if !utf8.Valid(data) {
		for _, b := range data {
			if charmap.Windows1252.DecodeByte(b) == utf8.RuneError {
				return "", Binary
			}
		}
		decoded, err := charmap.Windows1252.NewDecoder().Bytes(data)
		if err != nil {
			return "", Binary
		}
		data = decoded
	}
	// Match cursor-left before stripping ANSI, then check whole lines
	// after removing any surrounding color codes and normalizing newlines.
	s := pagerOverwrite.ReplaceAllString(string(data), "")
	s = terminal.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = pagerLine.ReplaceAllString(s, "")
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return "", Binary
		}
	}
	if strings.TrimSpace(s) == "" {
		return "", Empty
	}
	return s, nil
}
