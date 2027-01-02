package crypto

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"strings"
)

// SealedPrefix marks a text written by SealText. Text without it was stored before the encryption existed.
const SealedPrefix = "enc:v1:"

// SealText compresses and encrypts a long text. Encrypted text cannot be compressed by PostgreSQL later.
func SealText(text string) (string, error) {
	if text == "" {
		return "", nil
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err := io.WriteString(z, text); err != nil {
		return "", err
	}
	if err := z.Close(); err != nil {
		return "", err
	}
	sealed, err := Encrypt(b.String())
	if err != nil {
		return "", err
	}
	return SealedPrefix + sealed, nil
}

// OpenText returns the text given to SealText, or the same text when it was never sealed.
func OpenText(stored string) (string, error) {
	sealed, ok := strings.CutPrefix(stored, SealedPrefix)
	if !ok {
		return stored, nil
	}
	packed, err := Decrypt(sealed)
	if err != nil {
		return "", fmt.Errorf("open sealed text, was SECRET_KEY changed? %w", err)
	}
	z, err := gzip.NewReader(strings.NewReader(packed))
	if err != nil {
		return "", err
	}
	text, err := io.ReadAll(z)
	return string(text), err
}
