package unm

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"testing"
)

func TestSeal(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	for _, size := range []int{0, 1, blockSize - 1, blockSize, blockSize + 1, 3 * blockSize} {
		data := make([]byte, size)
		rand.Read(data)
		var stored bytes.Buffer
		w, err := seal(&stored, key)
		if err != nil {
			t.Fatal(err)
		}
		for rest := data; len(rest) > 0; { // pieces that do not fit the blocks
			n := min(len(rest), 40_000)
			if _, err := w.Write(rest[:n]); err != nil {
				t.Fatal(err)
			}
			rest = rest[n:]
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		open := func(key, b []byte) ([]byte, error) {
			r, err := unseal(bytes.NewReader(b), key)
			if err != nil {
				return nil, err
			}
			return io.ReadAll(r)
		}
		if got, err := open(key, stored.Bytes()); err != nil || !bytes.Equal(got, data) {
			t.Fatalf("%d: %v", size, err)
		}
		changed := bytes.Clone(stored.Bytes())
		changed[len(changed)-1] ^= 1
		bad := map[string][]byte{"changed": changed, "cut": stored.Bytes()[:stored.Len()-1]}
		if size > blockSize {
			bad["without the end"] = stored.Bytes()[:len(magic)+saltSize+blockSize+16]
		}
		for name, b := range bad {
			if _, err := open(key, b); !errors.Is(err, errDamaged) {
				t.Errorf("%d %s: %v", size, name, err)
			}
		}
		if _, err := open(bytes.Repeat([]byte{8}, 32), stored.Bytes()); !errors.Is(err, errDamaged) {
			t.Errorf("%d other key: %v", size, err)
		}
	}
}

func TestKind(t *testing.T) {
	for head, want := range map[string]string{"": "empty", "\x1f\x8b\x08": "gzip", "PK\x03\x04": "zip", "<?xml v": "xml", "onu 1/2\r\nçã": "text", "a\x00b": "binary", "\xff\xfe\x01": "binary", "ok \xc3": "text"} {
		if got := kind([]byte(head)); got != want {
			t.Errorf("%q: %s, want %s", head, got, want)
		}
	}
}

func TestTidy(t *testing.T) {
	for in, want := range map[string]string{"/olt/a.zip": "olt/a.zip", "/": "_", "/a\nb\u202ec": "a_b_c", "/\xd6\xd0": "_"} {
		if got := tidy(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
