// Package redact masks secrets in configuration text and flags what looks like an unmasked secret.
package redact

// Span is a position in the MASKED text. Line is 1-based. Start and End are 0-based
// Unicode code point offsets in the line, End exclusive.
type Span struct {
	Line  int    `json:"line"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Type  string `json:"type,omitempty"`   // masks: senha, psk, community, chave, hash, certificado, token, usuario, regra
	Cause string `json:"reason,omitempty"` // suspicions: text shown to the user
}

// Rule is an extra pattern created by the user.
type Rule struct {
	Literal   string // decrypted value to mask everywhere
	KeyPrefix string // text right before the value, e.g. "auth-token="
}

// Result keeps the same number of lines as the input.
type Result struct {
	Lines      []string
	Masks      []Span
	Suspicions []Span
}

// Engine masks secrets with a stable keyed identifier.
type Engine struct {
	key []byte
}

// New creates an Engine.
func New(hmacKey []byte) *Engine { return &Engine{key: hmacKey} }
