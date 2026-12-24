// Package totp implements the six-digit codes of authenticator apps (RFC 6238).
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // what every authenticator app uses
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const period = 30

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret returns 160 random bits in the format the apps accept.
func NewSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b) // never fails, see crypto/rand
	return encoding.EncodeToString(b)
}

// URI is the content of the QR code.
func URI(issuer, account, secret string) string {
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" +
		strings.ReplaceAll(url.Values{"secret": {secret}, "issuer": {issuer}}.Encode(), "+", "%20")
}

func code(key []byte, step int64) string {
	mac := hmac.New(sha1.New, key)
	_ = binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	n := binary.BigEndian.Uint32(sum[sum[19]&0xf:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// Verify accepts the current code and its neighbors, for clocks slightly off. It returns the
// step of the code: the caller must refuse a step already used.
func Verify(secret, input string, now time.Time) (step int64, ok bool) {
	key, err := encoding.DecodeString(secret)
	if err != nil || len(key) == 0 || len(input) != 6 {
		return 0, false
	}
	current := now.Unix() / period
	for s := current - 1; s <= current+1; s++ {
		if subtle.ConstantTimeCompare([]byte(code(key, s)), []byte(input)) == 1 {
			step, ok = s, true
		}
	}
	return step, ok
}
