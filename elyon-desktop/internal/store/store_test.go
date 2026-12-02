package store

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"elyon/internal/crypto"
)

// testProtector imite DPAPI de facon portable : AES-256-GCM avec l'entropie en AAD.
type testProtector struct{ aead *crypto.AEAD }

func newTestProtector(t testing.TB) *testProtector {
	t.Helper()
	aead, err := crypto.NewAEAD(bytes.Repeat([]byte{0x42}, crypto.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return &testProtector{aead: aead}
}

func (p *testProtector) Protect(plaintext, entropy []byte) ([]byte, error) {
	nonce := make([]byte, crypto.NonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	ct, err := p.aead.Seal(nonce, plaintext, entropy)
	if err != nil {
		return nil, err
	}
	return append(nonce, ct...), nil
}

func (p *testProtector) Unprotect(blob, entropy []byte) ([]byte, error) {
	if len(blob) < crypto.NonceSize {
		return nil, errors.New("blob trop court")
	}
	return p.aead.Open(blob[:crypto.NonceSize], blob[crypto.NonceSize:], entropy)
}

func openTest(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(dir, newTestProtector(t))
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func reopen(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir, newTestProtector(t))
	if err != nil {
		t.Fatalf("reouverture: %v", err)
	}
	return s
}

func readFormat(t *testing.T, dir string) fileFormat {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	var ff fileFormat
	if err := json.Unmarshal(data, &ff); err != nil {
		t.Fatal(err)
	}
	return ff
}

func writeFormat(t *testing.T, dir string, ff fileFormat) {
	t.Helper()
	data, _ := json.Marshal(ff)
	if err := os.WriteFile(filepath.Join(dir, fileName), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

const peerA = "123e4567-e89b-12d3-a456-426614174000"

func TestPutGetRoundTrip(t *testing.T) {
	s, _ := openTest(t)
	if err := s.Put("alpha", []byte("secret un")); err != nil {
		t.Fatal(err)
	}
	if err := s.Put("beta", []byte("secret deux")); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get("alpha")
	if err != nil || string(got) != "secret un" {
		t.Fatalf("Get alpha: %q %v", got, err)
	}
	if err := s.Put("alpha", []byte("remplace")); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get("alpha"); string(got) != "remplace" {
		t.Fatalf("remplacement: %q", got)
	}
	if l := s.List(); len(l) != 2 || l[0] != "alpha" || l[1] != "beta" {
		t.Fatalf("liste: %v", l)
	}
}

func TestGetAndDeleteMissing(t *testing.T) {
	s, _ := openTest(t)
	if _, err := s.Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get absent: %v", err)
	}
	if err := s.Delete("nope"); err != nil {
		t.Fatalf("Delete absent doit reussir: %v", err)
	}
	s.Put("x", []byte("1"))
	if err := s.Delete("x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("x"); !errors.Is(err, ErrNotFound) {
		t.Fatal("secret supprime encore present")
	}
}

func TestPersistenceAcrossOpen(t *testing.T) {
	s, dir := openTest(t)
	s.Put("alpha", []byte("persistant"))
	s.Put("beta", []byte("autre"))
	s.Delete("beta")

	s2 := reopen(t, dir)
	if got, err := s2.Get("alpha"); err != nil || string(got) != "persistant" {
		t.Fatalf("apres reouverture: %q %v", got, err)
	}
	if _, err := s2.Get("beta"); !errors.Is(err, ErrNotFound) {
		t.Fatal("la suppression doit etre persistante")
	}
}

func TestFileNeverContainsPlaintext(t *testing.T) {
	s, dir := openTest(t)
	secret := []byte("SuperSecretValue-1234567890-abcdef")
	s.Put("alpha", secret)
	raw, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	for name, needle := range map[string][]byte{
		"clair":  secret,
		"base64": []byte(base64.StdEncoding.EncodeToString(secret)),
		"hex":    []byte(hex.EncodeToString(secret)),
	} {
		if bytes.Contains(raw, needle) {
			t.Fatalf("le secret apparait en %s dans le fichier", name)
		}
	}
}

func TestBlobSwapBetweenNamesIsDetected(t *testing.T) {
	s, dir := openTest(t)
	s.Put("alpha", []byte("secret de alpha"))
	s.Put("beta", []byte("secret de beta"))
	ff := readFormat(t, dir)
	ff.Entries["alpha"], ff.Entries["beta"] = ff.Entries["beta"], ff.Entries["alpha"]
	writeFormat(t, dir, ff)

	s2 := reopen(t, dir)
	if _, err := s2.Get("alpha"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("un blob rejoue sous un autre nom doit etre refuse: %v", err)
	}
	if _, err := s2.Get("beta"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("idem pour beta: %v", err)
	}
}

func TestTamperedBlobIsDetected(t *testing.T) {
	s, dir := openTest(t)
	s.Put("alpha", []byte("secret"))
	ff := readFormat(t, dir)
	blob, _ := base64.StdEncoding.DecodeString(ff.Entries["alpha"])
	blob[len(blob)-1] ^= 0x01
	ff.Entries["alpha"] = base64.StdEncoding.EncodeToString(blob)
	writeFormat(t, dir, ff)

	if _, err := reopen(t, dir).Get("alpha"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("blob altere accepte: %v", err)
	}
}

func TestCorruptFilesAreRejectedAndNeverOverwritten(t *testing.T) {
	tooMany := fileFormat{Version: 1, Entries: map[string]string{}}
	for i := 0; i <= MaxEntries; i++ {
		tooMany.Entries[fmt.Sprintf("n%d", i)] = "AQ=="
	}
	tooManyJSON, _ := json.Marshal(tooMany)
	cases := map[string]string{
		"pas du JSON":             `abc`,
		"vide":                    ``,
		"mauvaise version":        `{"version":2,"entries":{}}`,
		"version absente":         `{"entries":{}}`,
		"champ inconnu":           `{"version":1,"entries":{},"extra":1}`,
		"donnees apres":           `{"version":1,"entries":{}} {}`,
		"base64 invalide":         `{"version":1,"entries":{"a":"!!!"}}`,
		"nom invalide":            `{"version":1,"entries":{"a b":"AQ=="}}`,
		"blob vide":               `{"version":1,"entries":{"a":""}}`,
		"trop d'entrees":          string(tooManyJSON),
		"entrees de mauvais type": `{"version":1,"entries":[]}`,
	}
	for name, content := range cases {
		dir := t.TempDir()
		path := filepath.Join(dir, fileName)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir, newTestProtector(t)); !errors.Is(err, ErrCorrupt) {
			t.Errorf("%s: erreur %v, attendu ErrCorrupt", name, err)
		}
		after, _ := os.ReadFile(path)
		if string(after) != content {
			t.Errorf("%s: le fichier corrompu a ete modifie", name)
		}
	}
	// Fichier trop gros.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, fileName), make([]byte, maxFileBytes+1), 0o600)
	if _, err := Open(dir, newTestProtector(t)); !errors.Is(err, ErrCorrupt) {
		t.Errorf("fichier enorme: %v", err)
	}
}

func TestOpenWithoutProtector(t *testing.T) {
	if _, err := Open(t.TempDir(), nil); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("protecteur absent: %v", err)
	}
}
