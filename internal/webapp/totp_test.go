package webapp

import (
	"strings"
	"testing"
	"time"
)

// RFC 6238's SHA-1 test vectors (appendix B), six digits of each.
func TestTOTPVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got := totpCode(secret, at/totpPeriod); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
	now := time.Unix(1111111111, 0)
	step := totpStep(now)
	for _, c := range []struct {
		code string
		last int64
		ok   bool
	}{
		{totpCode(secret, step), 0, true},
		{totpCode(secret, step-1), 0, true}, // a step either side
		{totpCode(secret, step+1), 0, true},
		{totpCode(secret, step-2), 0, false},
		{totpCode(secret, step), step, false}, // accepted once
		{"12345", 0, false},
		{"12a456", 0, false},
	} {
		if _, ok := totpCheck(secret, c.code, now, c.last); ok != c.ok {
			t.Errorf("%q after %d: %v", c.code, c.last, ok)
		}
	}
	if u := totpURI(secret, "kumo", "ir.example.com"); !strings.HasPrefix(u, "otpauth://totp/Iridium:kumo@ir.example.com?") || !strings.Contains(u, "secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ") {
		t.Fatalf("uri %s", u)
	}
}
