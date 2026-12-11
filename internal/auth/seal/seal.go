// Package seal encrypts secrets at rest with AES-256-GCM under the deployment
// key. Each sealed value is bound to the row and column that hold it, so a
// value copied to another row, column or table does not open.
//
// Nothing in this package puts a key, a plaintext or a sealed value into an
// error, and the Sealer and Sealed types redact themselves in fmt and slog.
package seal

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
)

// KeySize is the deployment key length in bytes.
const KeySize = 32

// version1 is the first byte of every value sealed with AES-256-GCM and the
// associated data layout below.
const version1 byte = 1

// adContext starts the associated data, so a sealed value cannot be confused
// with anything else encrypted under the same key.
const adContext = "mithrandir/seal/v1"

const redacted = "[redacted]"

// ErrOpen is returned for every failure to open a sealed value: wrong key,
// wrong associated data, tampering, truncation or an unknown version. The
// causes are deliberately not told apart.
var ErrOpen = errors.New("seal: cannot open sealed value")

// AD names the row a sealed value belongs to. All three fields are required.
type AD struct {
	Table  string
	Column string
	ID     string
}

func (ad AD) bytes() ([]byte, error) {
	if ad.Table == "" || ad.Column == "" || ad.ID == "" {
		return nil, errors.New("seal: associated data needs a table, a column and an id")
	}
	out := make([]byte, 0, len(adContext)+len(ad.Table)+len(ad.Column)+len(ad.ID)+16)
	for _, field := range []string{adContext, ad.Table, ad.Column, ad.ID} {
		out = binary.BigEndian.AppendUint32(out, uint32(len(field))) //nolint:gosec // G115: fields are short strings, far below 4 GiB
		out = append(out, field...)
	}
	return out, nil
}

// Sealed is a sealed value as stored in a `*_sealed` BLOB column. Its layout
// is a version byte, the GCM nonce, then the ciphertext and tag.
type Sealed []byte

// String returns a placeholder, never the bytes.
func (Sealed) String() string { return redacted }

// GoString returns a placeholder for %#v.
func (Sealed) GoString() string { return redacted }

// Format prints a placeholder for every fmt verb.
func (Sealed) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// LogValue keeps the bytes out of slog output.
func (Sealed) LogValue() slog.Value { return slog.StringValue(redacted) }

// Sealer seals and opens values under one deployment key. It is safe for
// concurrent use.
type Sealer struct {
	aead   cipher.AEAD
	random io.Reader
}

// New returns a Sealer for a raw 32-byte key. random supplies nonces; pass
// crypto/rand.Reader outside tests.
func New(key []byte, random io.Reader) (*Sealer, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("seal: key must be %d bytes, got %d", KeySize, len(key))
	}
	if random == nil {
		return nil, errors.New("seal: a random source is required")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("seal: cannot create cipher")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("seal: cannot create GCM")
	}
	return &Sealer{aead: aead, random: random}, nil
}

// ParseKey returns a Sealer for a deployment key given as standard base64 of
// 32 bytes, the form the configuration uses.
func ParseKey(b64 string, random io.Reader) (*Sealer, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(b64)
	if err != nil {
		return nil, errors.New("seal: deployment key is not standard base64")
	}
	defer clear(key)
	return New(key, random)
}

// Seal encrypts plaintext bound to ad.
func (s *Sealer) Seal(plaintext []byte, ad AD) (Sealed, error) {
	adBytes, err := ad.bytes()
	if err != nil {
		return nil, err
	}
	nonceSize := s.aead.NonceSize()
	out := make([]byte, 1+nonceSize, 1+nonceSize+len(plaintext)+s.aead.Overhead())
	out[0] = version1
	if _, err := io.ReadFull(s.random, out[1:]); err != nil {
		return nil, fmt.Errorf("seal: read nonce: %w", err)
	}
	return s.aead.Seal(out, out[1:], plaintext, adBytes), nil //nolint:gosec // G407: false positive, the nonce is read from s.random just above
}

// Open decrypts a value sealed for ad. Any failure returns ErrOpen.
func (s *Sealer) Open(sealed Sealed, ad AD) ([]byte, error) {
	adBytes, err := ad.bytes()
	if err != nil {
		return nil, err
	}
	nonceSize := s.aead.NonceSize()
	if len(sealed) < 1+nonceSize+s.aead.Overhead() || sealed[0] != version1 {
		return nil, ErrOpen
	}
	plain, err := s.aead.Open(nil, sealed[1:1+nonceSize], sealed[1+nonceSize:], adBytes)
	if err != nil {
		return nil, ErrOpen
	}
	if plain == nil {
		plain = []byte{}
	}
	return plain, nil
}

// String returns a placeholder, never key material.
func (Sealer) String() string { return redacted }

// GoString returns a placeholder for %#v.
func (Sealer) GoString() string { return redacted }

// Format prints a placeholder for every fmt verb.
func (Sealer) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// LogValue keeps key material out of slog output.
func (Sealer) LogValue() slog.Value { return slog.StringValue(redacted) }
