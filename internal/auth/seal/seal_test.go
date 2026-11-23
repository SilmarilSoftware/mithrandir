package seal_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
)

func testKey(t *testing.T, fill byte) []byte {
	t.Helper()
	return bytes.Repeat([]byte{fill}, seal.KeySize)
}

func newSealer(t *testing.T, key []byte) *seal.Sealer {
	t.Helper()
	s, err := seal.New(key, rand.Reader)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

var tokenAD = seal.AD{Table: "plex_credentials", Column: "token_sealed", ID: "0b6f1c1e-1f0e-4c0a-9a57-3f1f2d6c9e01"}

func TestSealOpenRoundTrip(t *testing.T) {
	s := newSealer(t, testKey(t, 7))
	for _, plain := range [][]byte{[]byte("plex-token-abc123"), {}, bytes.Repeat([]byte("x"), 4096)} {
		sealed, err := s.Seal(plain, tokenAD)
		if err != nil {
			t.Fatalf("Seal: %v", err)
		}
		if len(plain) > 0 && bytes.Contains(sealed, plain) {
			t.Fatalf("sealed value contains the plaintext")
		}
		got, err := s.Open(sealed, tokenAD)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		if !bytes.Equal(got, plain) {
			t.Fatalf("Open = %q, want %q", got, plain)
		}
	}
}

func TestSealUsesFreshNonce(t *testing.T) {
	s := newSealer(t, testKey(t, 7))
	a, err := s.Seal([]byte("same"), tokenAD)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Seal([]byte("same"), tokenAD)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, b) {
		t.Fatal("two seals of the same value are identical")
	}
}

func TestOpenFails(t *testing.T) {
	s := newSealer(t, testKey(t, 7))
	sealed, err := s.Seal([]byte("plex-token-abc123"), tokenAD)
	if err != nil {
		t.Fatal(err)
	}
	flipped := bytes.Clone(sealed)
	flipped[len(flipped)-1] ^= 1
	badVersion := bytes.Clone(sealed)
	badVersion[0] = 0xff

	tests := []struct {
		name   string
		sealer *seal.Sealer
		sealed []byte
		ad     seal.AD
	}{
		{"wrong key", newSealer(t, testKey(t, 8)), sealed, tokenAD},
		{"wrong table", s, sealed, seal.AD{Table: "ai_providers", Column: tokenAD.Column, ID: tokenAD.ID}},
		{"wrong column", s, sealed, seal.AD{Table: tokenAD.Table, Column: "pin_sealed", ID: tokenAD.ID}},
		{"wrong id", s, sealed, seal.AD{Table: tokenAD.Table, Column: tokenAD.Column, ID: "other-row"}},
		// Length-prefixed fields: moving text between fields must not collide.
		{"shifted fields", s, sealed, seal.AD{Table: tokenAD.Table + tokenAD.Column[:1], Column: tokenAD.Column[1:], ID: tokenAD.ID}},
		{"tampered ciphertext", s, flipped, tokenAD},
		{"unknown version", s, badVersion, tokenAD},
		{"truncated", s, sealed[:10], tokenAD},
		{"empty", s, nil, tokenAD},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.sealer.Open(tt.sealed, tt.ad)
			if !errors.Is(err, seal.ErrOpen) {
				t.Fatalf("Open error = %v, want ErrOpen", err)
			}
			if got != nil {
				t.Fatalf("Open returned %q on failure", got)
			}
		})
	}
}

func TestADRequiresEveryField(t *testing.T) {
	s := newSealer(t, testKey(t, 7))
	for _, ad := range []seal.AD{
		{Column: "c", ID: "i"},
		{Table: "t", ID: "i"},
		{Table: "t", Column: "c"},
	} {
		if _, err := s.Seal([]byte("v"), ad); err == nil {
			t.Errorf("Seal with %+v succeeded", ad)
		}
		if _, err := s.Open([]byte("v"), ad); err == nil {
			t.Errorf("Open with %+v succeeded", ad)
		}
	}
}

func TestNewRejectsBadKeys(t *testing.T) {
	for _, n := range []int{0, 16, 31, 33, 64} {
		if _, err := seal.New(make([]byte, n), rand.Reader); err == nil {
			t.Errorf("New with a %d-byte key succeeded", n)
		}
	}
	if _, err := seal.New(testKey(t, 1), nil); err == nil {
		t.Error("New with a nil random source succeeded")
	}
}

func TestParseKey(t *testing.T) {
	key := testKey(t, 9)
	s, err := seal.ParseKey(base64.StdEncoding.EncodeToString(key), rand.Reader)
	if err != nil {
		t.Fatalf("ParseKey: %v", err)
	}
	sealed, err := s.Seal([]byte("v"), tokenAD)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newSealer(t, key).Open(sealed, tokenAD); err != nil {
		t.Fatalf("a parsed key and the raw key disagree: %v", err)
	}
	for _, bad := range []string{"", "not base64!", base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		if _, err := seal.ParseKey(bad, rand.Reader); err == nil {
			t.Errorf("ParseKey(%q) succeeded", bad)
		}
	}
}

// failingReader stands in for a broken random source.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("no entropy") }

func TestSealFailsWithoutRandomness(t *testing.T) {
	s, err := seal.New(testKey(t, 7), failingReader{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Seal([]byte("v"), tokenAD); err == nil {
		t.Fatal("Seal succeeded without randomness")
	}
}

// TestSecretsStayOutOfLogsAndErrors logs the sealer, sealed values and every
// error through real slog handlers and fmt, and checks that no form of the
// key, the plaintext or the sealed bytes appears.
func TestSecretsStayOutOfLogsAndErrors(t *testing.T) {
	key := testKey(t, 0x5a)
	plain := []byte("plex-token-SUPERSECRET")
	s := newSealer(t, key)
	sealed, err := s.Seal(plain, tokenAD)
	if err != nil {
		t.Fatal(err)
	}

	var errs []error
	collect := func(_ any, err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	collect(newSealer(t, testKey(t, 1)).Open(sealed, tokenAD))
	collect(s.Open(sealed[:5], tokenAD))
	collect(s.Open(sealed, seal.AD{}))
	collect(seal.New(key[:31], rand.Reader))
	collect(seal.ParseKey(base64.StdEncoding.EncodeToString(key)+"!", rand.Reader))
	collect(seal.ParseKey(base64.StdEncoding.EncodeToString(key[:16]), rand.Reader))
	collect(seal.New(key, failingReader{}))
	broken, _ := seal.New(key, failingReader{})
	collect(broken.Seal(plain, tokenAD))
	if len(errs) < 7 {
		t.Fatalf("collected %d errors, want at least 7", len(errs))
	}

	var buf bytes.Buffer
	for _, h := range []slog.Handler{
		slog.NewTextHandler(&buf, nil),
		slog.NewJSONHandler(&buf, nil),
	} {
		log := slog.New(h)
		log.Info("sealer", "sealer", s, "sealed", sealed)
		for _, err := range errs {
			log.Error("failure", "err", err)
		}
	}
	for _, v := range []any{s, *s, sealed} {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X"} {
			fmt.Fprintf(&buf, verb+"\n", v)
		}
	}
	for _, err := range errs {
		fmt.Fprintf(&buf, "%v %+v %#v\n", err, err, err)
	}
	out := buf.String()

	forbidden := map[string][]byte{"key": key, "plaintext": plain, "sealed value": sealed}
	for name, b := range forbidden {
		for _, form := range []string{
			string(b),
			hex.EncodeToString(b),
			strings.ToUpper(hex.EncodeToString(b)),
			base64.StdEncoding.EncodeToString(b),
			base64.RawStdEncoding.EncodeToString(b),
			fmt.Sprintf("%d", b),
		} {
			// Check a prefix long enough to be unique to the secret.
			probe := form
			if len(probe) > 24 {
				probe = probe[:24]
			}
			if strings.Contains(out, probe) {
				t.Errorf("output contains the %s (%q):\n%s", name, probe, out)
			}
		}
	}
}
