package unm

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
)

// A stored file is a header and blocks encrypted with AES-GCM under a key of its own. The number of each
// block and a mark on the last one are part of the nonce, so a file cut or out of order does not open.
const (
	magic     = "UNM1"
	saltSize  = 16
	blockSize = 64 << 10
)

var errDamaged = errors.New("stored file is damaged or SECRET_KEY changed")

type sealed struct {
	aead  cipher.AEAD
	count uint64
}

func newSealed(key, salt []byte) (*sealed, error) {
	k, err := hkdf.Key(sha256.New, key, salt, magic, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	return &sealed{aead: aead}, err
}

func (s *sealed) nonce(last bool) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n[3:], s.count)
	if last {
		n[11] = 1
	}
	s.count++
	return n
}

type sealer struct {
	*sealed
	to  io.Writer
	buf []byte
}

func seal(to io.Writer, key []byte) (*sealer, error) {
	salt := make([]byte, saltSize)
	rand.Read(salt)
	s, err := newSealed(key, salt)
	if err != nil {
		return nil, err
	}
	_, err = to.Write(append([]byte(magic), salt...))
	return &sealer{s, to, make([]byte, 0, blockSize)}, err
}

func (s *sealer) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		if len(s.buf) == blockSize { // only now it is known that this is not the last
			if err := s.flush(false); err != nil {
				return 0, err
			}
		}
		n := min(blockSize-len(s.buf), len(p))
		s.buf, p = append(s.buf, p[:n]...), p[n:]
	}
	return total, nil
}

func (s *sealer) flush(last bool) error {
	_, err := s.to.Write(s.aead.Seal(nil, s.nonce(last), s.buf, nil))
	s.buf = s.buf[:0]
	return err
}

// Close writes the last block. It does not close the file below.
func (s *sealer) Close() error { return s.flush(true) }

type opener struct {
	*sealed
	from *bufio.Reader
	buf  []byte
	rest []byte
	done bool
}

func unseal(from io.Reader, key []byte) (*opener, error) {
	head := make([]byte, len(magic)+saltSize)
	if _, err := io.ReadFull(from, head); err != nil || !bytes.HasPrefix(head, []byte(magic)) {
		return nil, errDamaged
	}
	s, err := newSealed(key, head[len(magic):])
	if err != nil {
		return nil, err
	}
	return &opener{sealed: s, from: bufio.NewReader(from), buf: make([]byte, blockSize+s.aead.Overhead())}, nil
}

func (o *opener) Read(p []byte) (int, error) {
	for len(o.rest) == 0 {
		if o.done {
			return 0, io.EOF
		}
		n, err := io.ReadFull(o.from, o.buf)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return 0, err
		}
		if err == nil {
			_, err = o.from.Peek(1)
		}
		o.done = err != nil
		if o.rest, err = o.aead.Open(o.buf[:0], o.nonce(o.done), o.buf[:n], nil); err != nil {
			return 0, errDamaged
		}
	}
	n := copy(p, o.rest)
	o.rest = o.rest[n:]
	return n, nil
}
