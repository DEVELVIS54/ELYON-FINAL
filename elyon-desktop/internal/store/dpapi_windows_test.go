//go:build windows

package store

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"elyon/internal/config"
	"elyon/internal/crypto"
)

// Ces tests utilisent le VRAI DPAPI de Windows, mais uniquement dans des
// dossiers temporaires : ils ne touchent jamais aux donnees reelles d'Elyon.

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDPAPIRoundTrip(t *testing.T) {
	p, err := newDefaultProtector()
	if err != nil {
		t.Fatal(err)
	}
	entropy := []byte("contexte-de-test")
	for _, n := range []int{1, 32, 1000, MaxSecretBytes} {
		plain := randomBytes(t, n)
		blob, err := p.Protect(plain, entropy)
		if err != nil {
			t.Fatalf("taille %d: %v", n, err)
		}
		if n >= 16 && bytes.Contains(blob, plain) {
			t.Fatalf("taille %d: le blob contient le secret en clair", n)
		}
		back, err := p.Unprotect(blob, entropy)
		if err != nil || !bytes.Equal(back, plain) {
			t.Fatalf("taille %d: aller-retour incorrect: %v", n, err)
		}
	}
}

func TestDPAPIEntropyBinding(t *testing.T) {
	p, _ := newDefaultProtector()
	blob, err := p.Protect([]byte("secret"), []byte("contexte A"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Unprotect(blob, []byte("contexte B")); err == nil {
		t.Fatal("un autre contexte ne doit pas pouvoir dechiffrer")
	}
	if _, err := p.Unprotect(blob, []byte("contexte A")); err != nil {
		t.Fatalf("le bon contexte doit fonctionner: %v", err)
	}
}

func TestDPAPIDetectsTampering(t *testing.T) {
	p, _ := newDefaultProtector()
	entropy := []byte("ctx")
	blob, err := p.Protect(randomBytes(t, 64), entropy)
	if err != nil {
		t.Fatal(err)
	}
	for _, pos := range []int{len(blob) - 1, len(blob) / 2, len(blob) - 10} {
		bad := append([]byte(nil), blob...)
		bad[pos] ^= 0x01
		if _, err := p.Unprotect(bad, entropy); err == nil {
			t.Fatalf("blob altere a l'octet %d accepte", pos)
		}
	}
	if _, err := p.Unprotect(blob[:len(blob)-5], entropy); err == nil {
		t.Fatal("blob tronque accepte")
	}
}

func TestDPAPIRejectsEmptyAndGarbage(t *testing.T) {
	p, _ := newDefaultProtector()
	if _, err := p.Protect(nil, []byte("ctx")); err == nil {
		t.Fatal("donnees vides acceptees")
	}
	if _, err := p.Unprotect(nil, []byte("ctx")); err == nil {
		t.Fatal("blob vide accepte")
	}
	if _, err := p.Unprotect(randomBytes(t, 100), []byte("ctx")); err == nil {
		t.Fatal("octets aleatoires acceptes comme blob")
	}
}

func TestStoreWithRealDPAPI(t *testing.T) {
	p, _ := newDefaultProtector()
	dir := t.TempDir()
	s, err := Open(dir, p)
	if err != nil {
		t.Fatal(err)
	}
	key := randomBytes(t, crypto.KeySize)
	if err := s.PutKey(peerA, key); err != nil {
		t.Fatal(err)
	}
	custom := config.Default()
	custom.Network.Port = 50321
	if err := s.SaveSettings(custom); err != nil {
		t.Fatal(err)
	}

	s2, err := Open(dir, p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.GetKey(peerA)
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("cle relue: %v", err)
	}
	set, err := s2.LoadSettings()
	if err != nil || set != custom {
		t.Fatalf("parametres relus: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	for name, needle := range map[string][]byte{
		"cle brute":  key,
		"cle en hex": []byte(hex.EncodeToString(key)),
		"cle base64": []byte(base64.StdEncoding.EncodeToString(key)),
		"un reglage": []byte("auto_reconnect"),
		"le port":    []byte("50321"),
	} {
		if bytes.Contains(raw, needle) {
			t.Fatalf("%s lisible dans le fichier", name)
		}
	}
}

func TestStoreWithRealDPAPIDetectsBlobSwap(t *testing.T) {
	p, _ := newDefaultProtector()
	dir := t.TempDir()
	s, err := Open(dir, p)
	if err != nil {
		t.Fatal(err)
	}
	s.Put("alpha", []byte("secret de alpha"))
	s.Put("beta", []byte("secret de beta"))
	ff := readFormat(t, dir)
	ff.Entries["alpha"], ff.Entries["beta"] = ff.Entries["beta"], ff.Entries["alpha"]
	writeFormat(t, dir, ff)

	s2, err := Open(dir, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Get("alpha"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("blob echange entre deux noms accepte: %v", err)
	}
}

func TestDefaultProtectorIsAvailable(t *testing.T) {
	p, err := newDefaultProtector()
	if err != nil || p == nil {
		t.Fatalf("DPAPI doit etre disponible sous Windows: %v", err)
	}
}
