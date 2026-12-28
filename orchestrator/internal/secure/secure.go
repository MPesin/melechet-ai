// Package secure holds the application's cryptography: transcript encryption,
// envelope encryption for PII, and token hashing.
package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Keys is derived from the master key, which lives in a file outside the
// database and its backups.
type Keys struct {
	transcript cipher.AEAD // run events and messages
	wrap       cipher.AEAD // wraps per-user PII data keys
	emailIndex []byte      // keys the hash that finds a person by email address
}

// LoadKeys reads a base64 32-byte master key from path.
func LoadKeys(path string) (*Keys, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read master key: %w", err)
	}
	master, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(master) != 32 {
		return nil, errors.New("master key must be 32 bytes, base64 encoded")
	}
	k := &Keys{}
	if k.transcript, err = derive(master, "transcripts"); err != nil {
		return nil, err
	}
	if k.wrap, err = derive(master, "pii-key-wrap"); err != nil {
		return nil, err
	}
	if k.emailIndex, err = hkdf.Key(sha256.New, master, nil, "agent-platform/email-index", 32); err != nil {
		return nil, err
	}
	return k, nil
}

// EmailHash is a keyed hash of an email address, the same for any spelling of
// its case and surrounding space. It lets a person be found by their address
// while the address itself stays encrypted. It is empty for an empty address.
func (k *Keys) EmailHash(email string) []byte {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil
	}
	m := hmac.New(sha256.New, k.emailIndex)
	m.Write([]byte(email))
	return m.Sum(nil)
}

// The "agent-platform/" labels below are the project's old name. They are
// inputs to key derivation: changing them changes every key, and nothing
// already encrypted could be read or found again. Keep them as they are.
func derive(master []byte, purpose string) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, master, nil, "agent-platform/"+purpose, 32)
	if err != nil {
		return nil, err
	}
	return newAEAD(key)
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func seal(a cipher.AEAD, plaintext []byte) []byte {
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err) // the system random source is broken
	}
	return a.Seal(nonce, nonce, plaintext, nil)
}

func open(a cipher.AEAD, sealed []byte) ([]byte, error) {
	if len(sealed) < a.NonceSize() {
		return nil, errors.New("ciphertext too short")
	}
	return a.Open(nil, sealed[:a.NonceSize()], sealed[a.NonceSize():], nil)
}

// SealTranscript encrypts a transcript body (event payload or message).
func (k *Keys) SealTranscript(plaintext []byte) []byte { return seal(k.transcript, plaintext) }

// OpenTranscript decrypts a value produced by SealTranscript.
func (k *Keys) OpenTranscript(sealed []byte) ([]byte, error) { return open(k.transcript, sealed) }

// DataKey is a per-record key for PII fields.
type DataKey struct{ aead cipher.AEAD }

// NewDataKey creates a random data key and returns it with its wrapped form.
func (k *Keys) NewDataKey() (*DataKey, []byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, nil, err
	}
	a, err := newAEAD(raw)
	if err != nil {
		return nil, nil, err
	}
	return &DataKey{a}, seal(k.wrap, raw), nil
}

// UnwrapDataKey recovers a data key from its wrapped form.
func (k *Keys) UnwrapDataKey(wrapped []byte) (*DataKey, error) {
	raw, err := open(k.wrap, wrapped)
	if err != nil {
		return nil, err
	}
	a, err := newAEAD(raw)
	if err != nil {
		return nil, err
	}
	return &DataKey{a}, nil
}

func (d *DataKey) Seal(field string) []byte { return seal(d.aead, []byte(field)) }

func (d *DataKey) Open(sealed []byte) (string, error) {
	b, err := open(d.aead, sealed)
	return string(b), err
}

// NewToken returns a random URL-safe token.
func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken is what gets stored: a leaked database does not reveal tokens.
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}
