package secure

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

func TestPasswordHash(t *testing.T) {
	h := HashPassword("correct horse battery")
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Fatalf("unexpected encoding %q", h)
	}
	if !CheckPassword(h, "correct horse battery") {
		t.Error("the right password was refused")
	}
	if CheckPassword(h, "correct horse batterY") {
		t.Error("a wrong password was accepted")
	}
	if CheckPassword("", "") || CheckPassword("$argon2id$v=19$m=1,t=1,p=1$$", "") {
		t.Error("a broken hash matched")
	}
	if HashPassword("same") == HashPassword("same") {
		t.Error("two hashes of one password are equal: no salt")
	}
}

func TestPasswordProblem(t *testing.T) {
	for pw, want := range map[string]string{
		"Abcdefgh1!":       "",
		"Shalom-2026-עולם": "", // Hebrew letters are allowed and count as neither capital nor small
		"Shalom 2026 !x":   "The password cannot contain spaces.",
		"Abcdefgh1!\t":     "The password cannot contain spaces.",
		"Abcdefgh1!\u00a0": "The password cannot contain spaces.",
		"Ab1!":             "The password needs at least 10 characters.",
		"abcdefghij":       "The password needs a capital letter, a number and a symbol.",
		"ABCDEFGHIJ1!":     "The password needs a small letter.",
		"Abcdefghij!":      "The password needs a number.",
		"Abcdefghij1":      "The password needs a symbol.",
		"":                 "The password needs at least 10 characters, a capital letter, a small letter, a number and a symbol.",
	} {
		if got := PasswordProblem(pw); got != want {
			t.Errorf("%q: %q, want %q", pw, got, want)
		}
	}
	if PasswordProblem("A1!"+strings.Repeat("a", 300)) == "" {
		t.Error("a password over 256 bytes was accepted")
	}
}

func TestPasswordNeeds(t *testing.T) {
	for pw, want := range map[string]string{
		"Abcdefgh1!":                     "",
		"abc":                            "length upper digit symbol",
		"Abcdefgh1! ":                    "spaces",
		"A1!" + strings.Repeat("a", 300): "too_long",
	} {
		if got := strings.Join(PasswordNeeds(pw), " "); got != want {
			t.Errorf("%q: %q, want %q", pw, got, want)
		}
	}
}

// RFC 6238 appendix B, SHA-1 rows (the RFC's 8-digit codes, last six digits).
func TestTOTPVectors(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	for _, c := range []struct {
		unix int64
		want string
	}{{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"}, {1234567890, "005924"}, {2000000000, "279037"}, {20000000000, "353130"}} {
		got, err := TOTPCode(secret, c.unix/30)
		if err != nil || got != c.want {
			t.Errorf("at %d: %s (%v), want %s", c.unix, got, err, c.want)
		}
	}
}

func TestCheckTOTP(t *testing.T) {
	secret := NewTOTPSecret()
	now := time.Unix(1_800_000_000, 0)
	step := TOTPStep(now)
	code, _ := TOTPCode(secret, step)
	if got := CheckTOTP(secret, code, now, 0); got != step {
		t.Fatalf("a current code was refused (%d)", got)
	}
	if CheckTOTP(secret, code, now, step) != 0 {
		t.Error("a code was accepted twice")
	}
	prev, _ := TOTPCode(secret, step-1)
	if CheckTOTP(secret, prev, now, 0) != step-1 {
		t.Error("a code from the step before was refused")
	}
	old, _ := TOTPCode(secret, step-3)
	if CheckTOTP(secret, old, now, 0) != 0 {
		t.Error("a code from 90 seconds ago was accepted")
	}
	if CheckTOTP(secret, "12345", now, 0) != 0 || CheckTOTP(secret, "", now, 0) != 0 {
		t.Error("a malformed code was accepted")
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes := NewRecoveryCodes(10)
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 14 || seen[c] {
			t.Fatalf("bad or repeated code %q", c)
		}
		seen[c] = true
	}
	if string(HashRecoveryCode(codes[0])) != string(HashRecoveryCode(" "+strings.ToUpper(strings.ReplaceAll(codes[0], "-", ""))+" ")) {
		t.Error("typing a code without dashes or in capitals changes it")
	}
}
