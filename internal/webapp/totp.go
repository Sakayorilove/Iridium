package webapp

// The authenticator code (TOTP, RFC 6238) a login key's second factor is: HMAC-SHA-1, 6 digits,
// 30-second steps, one step either side accepted; a step accepted once is not accepted again.

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"time"
)

const (
	totpPeriod = 30
	totpDigits = 6
	totpSkew   = 1  // steps accepted either side of now
	totpBytes  = 20 // a secret's length: SHA-1's block of 160 bits, as RFC 4226 recommends
)

var totpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// totpStep is the step t is in.
func totpStep(t time.Time) int64 { return t.Unix() / totpPeriod }

// totpCode is the code of secret at step (RFC 4226's HOTP of the step's counter).
func totpCode(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, v%1_000_000)
}

// totpCheck finds the step code is of, within totpSkew of now and after last (the step accepted
// before: one code is accepted once). ok false: none.
func totpCheck(secret []byte, code string, now time.Time, last int64) (int64, bool) {
	if len(code) != totpDigits {
		return 0, false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	at := totpStep(now)
	found, ok := int64(0), false
	for s := at - totpSkew; s <= at+totpSkew; s++ {
		// Every step is compared, in constant time, so the time taken says nothing of which.
		if subtle.ConstantTimeCompare([]byte(totpCode(secret, s)), []byte(code)) == 1 && s > last && !ok {
			found, ok = s, true
		}
	}
	return found, ok
}

// totpURI is the otpauth:// URI an authenticator app takes secret by (the QR code shows it):
// issuer Iridium, the account the login's name at this Iridium's host.
func totpURI(secret []byte, name, host string) string {
	account := name
	if host != "" {
		account += "@" + host
	}
	q := url.Values{}
	q.Set("secret", totpEncoding.EncodeToString(secret))
	q.Set("issuer", "Iridium")
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(totpDigits))
	q.Set("period", fmt.Sprint(totpPeriod))
	return "otpauth://totp/" + url.PathEscape("Iridium:"+account) + "?" + q.Encode()
}
