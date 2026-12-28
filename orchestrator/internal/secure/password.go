package secure

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2id with the second recommended setting of RFC 9106: 64 MiB, three
// passes, four lanes. Each hash takes that much memory, so only a few run
// at once; the rest wait.
const (
	argonTime    = 3
	argonMemory  = 64 * 1024
	argonThreads = 4
	argonKeyLen  = 32
)

var hashing = make(chan struct{}, 4)

func argonKey(password string, salt []byte, t, m uint32, p uint8, n uint32) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey([]byte(password), salt, t, m, p, n)
}

// HashPassword returns an encoded argon2id hash with a random salt.
func HashPassword(password string) string {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		panic(err)
	}
	key := argonKey(password, salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

var errBadHash = errors.New("not an argon2id hash")

// CheckPassword reports whether password matches an encoded hash. An empty
// hash matches nothing.
func CheckPassword(encoded, password string) bool {
	ok, err := checkPassword(encoded, password)
	return err == nil && ok
}

func checkPassword(encoded, password string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errBadHash
	}
	var v int
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return false, errBadHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m == 0 || t == 0 || p == 0 || m > 1<<20 || t > 16 {
		return false, errBadHash
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false, errBadHash
	}
	got := argonKey(password, salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// dummyHash is checked when there is no account, so a wrong address takes
// as long to answer as a wrong password.
var dummyHash = sync.OnceValue(func() string { return HashPassword(NewToken()) })

// WasteTime does the work of one password check for nothing.
func WasteTime(password string) { CheckPassword(dummyHash(), password) }

// The password rule. The API publishes it (GET /auth/options) and names
// what a refused password lacks with the same codes, so every client shows
// the rule from here.
const (
	MinPasswordLength = 10  // the fewest characters a new password may have
	MaxPasswordBytes  = 256 // the most bytes any password may have
)

// PasswordRules is what a new password must have, in the order clients show
// it. Whitespace is refused besides ("spaces"), and so is a password longer
// than MaxPasswordBytes ("too_long").
var PasswordRules = []string{"length", "upper", "lower", "digit", "symbol"}

// PasswordNeeds says what a new password lacks, as codes: those of
// PasswordRules, "spaces" or "too_long". None means it is acceptable.
// Passwords chosen before a rule changed keep working; only new ones are
// held to it.
func PasswordNeeds(pw string) []string {
	if len(pw) > MaxPasswordBytes {
		return []string{"too_long"}
	}
	if strings.IndexFunc(pw, unicode.IsSpace) >= 0 {
		return []string{"spaces"}
	}
	has := map[string]bool{"length": utf8.RuneCountInString(pw) >= MinPasswordLength}
	for _, r := range pw {
		switch {
		case unicode.IsUpper(r):
			has["upper"] = true
		case unicode.IsLower(r):
			has["lower"] = true
		case unicode.IsDigit(r):
			has["digit"] = true
		case unicode.IsLetter(r): // a letter with no case, as in Hebrew, is neither
		default:
			has["symbol"] = true
		}
	}
	var needs []string
	for _, rule := range PasswordRules {
		if !has[rule] {
			needs = append(needs, rule)
		}
	}
	return needs
}

var needWords = map[string]string{
	"length": fmt.Sprintf("at least %d characters", MinPasswordLength),
	"upper":  "a capital letter", "lower": "a small letter", "digit": "a number", "symbol": "a symbol",
}

// PasswordProblem is PasswordNeeds as an English sentence, or "" when the
// password is acceptable. Clients translate the codes themselves; this is
// for the account command and for an API client that shows the error as is.
func PasswordProblem(pw string) string {
	needs := PasswordNeeds(pw)
	switch {
	case len(needs) == 0:
		return ""
	case needs[0] == "too_long":
		return fmt.Sprintf("That password is too long; %d characters at most.", MaxPasswordBytes)
	case needs[0] == "spaces":
		return "The password cannot contain spaces."
	}
	words := make([]string, len(needs))
	for i, n := range needs {
		words[i] = needWords[n]
	}
	if len(words) == 1 {
		return "The password needs " + words[0] + "."
	}
	return "The password needs " + strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1] + "."
}
