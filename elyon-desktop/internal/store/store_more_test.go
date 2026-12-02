package store

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"elyon/internal/config"
	"elyon/internal/crypto"
)

func TestInvalidNames(t *testing.T) {
	s, _ := openTest(t)
	bad := []string{"", "a b", "a\x00b", "é", "a\\b", strings.Repeat("a", MaxNameLen+1), "a*b"}
	for _, n := range bad {
		if err := s.Put(n, []byte("x")); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Put(%q): %v", n, err)
		}
		if _, err := s.Get(n); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Get(%q): %v", n, err)
		}
		if err := s.Delete(n); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Delete(%q): %v", n, err)
		}
	}
	for _, n := range []string{"a", "kmaster/" + peerA, "x:y.z-1_2", strings.Repeat("a", MaxNameLen)} {
		if err := s.Put(n, []byte("x")); err != nil {
			t.Errorf("Put(%q) refuse: %v", n, err)
		}
	}
}

func TestSecretLimits(t *testing.T) {
	s, _ := openTest(t)
	if err := s.Put("a", nil); !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("secret vide: %v", err)
	}
	if err := s.Put("a", make([]byte, MaxSecretBytes+1)); !errors.Is(err, ErrSecretTooLarge) {
		t.Fatalf("secret trop gros: %v", err)
	}
	big := bytes.Repeat([]byte{7}, MaxSecretBytes)
	if err := s.Put("a", big); err != nil {
		t.Fatalf("secret a la limite: %v", err)
	}
	if got, err := s.Get("a"); err != nil || !bytes.Equal(got, big) {
		t.Fatal("aller-retour du secret maximal")
	}
}

func TestStoreFull(t *testing.T) {
	s, _ := openTest(t)
	for i := 0; i < MaxEntries; i++ {
		if err := s.Put(fmt.Sprintf("n%d", i), []byte("x")); err != nil {
			t.Fatalf("entree %d: %v", i, err)
		}
	}
	if err := s.Put("de-trop", []byte("x")); !errors.Is(err, ErrStoreFull) {
		t.Fatalf("coffre plein: %v", err)
	}
	if err := s.Put("n0", []byte("remplace")); err != nil {
		t.Fatalf("remplacer reste possible: %v", err)
	}
	s.Delete("n1")
	if err := s.Put("nouveau", []byte("x")); err != nil {
		t.Fatalf("apres suppression: %v", err)
	}
}

func TestAtomicWriteLeavesNoTempFiles(t *testing.T) {
	s, dir := openTest(t)
	for i := 0; i < 5; i++ {
		s.Put(fmt.Sprintf("n%d", i), []byte("x"))
	}
	s.Delete("n2")
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != fileName {
		t.Fatalf("fichiers inattendus: %v", entries)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(filepath.Join(dir, fileName))
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("permissions %v, attendu 0600", info.Mode().Perm())
		}
	}
}

func TestFailedSaveRollsBack(t *testing.T) {
	s, dir := openTest(t)
	if err := os.Mkdir(s.path, 0o700); err != nil { // le renommage final va echouer
		t.Fatal(err)
	}
	if err := s.Put("alpha", []byte("x")); err == nil {
		t.Fatal("l'echec d'ecriture doit etre signale")
	}
	if _, err := s.Get("alpha"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("l'ajout echoue doit etre annule: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("fichier temporaire oublie: %s", e.Name())
		}
	}
}

func TestConcurrentAccess(t *testing.T) {
	s, _ := openTest(t)
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				name := fmt.Sprintf("w%d-%d", w, i%5)
				s.Put(name, []byte(name))
				s.Get(name)
				s.List()
				if i%7 == 0 {
					s.Delete(name)
				}
			}
		}(w)
	}
	wg.Wait()
	for _, n := range s.List() {
		if got, err := s.Get(n); err != nil || string(got) != n {
			t.Fatalf("incoherence sur %s: %q %v", n, got, err)
		}
	}
}

func TestSettingsRoundTripAndEncryption(t *testing.T) {
	s, dir := openTest(t)
	got, err := s.LoadSettings()
	if err != nil || got != config.Default() {
		t.Fatalf("sans parametres enregistres: valeurs par defaut attendues (%v)", err)
	}
	custom := config.Default()
	custom.Files.ReceiveDir = `E:\DossierSecretElyon`
	custom.Network.Port = 50123
	if err := s.SaveSettings(custom); err != nil {
		t.Fatal(err)
	}
	back, err := reopen(t, dir).LoadSettings()
	if err != nil || back != custom {
		t.Fatalf("aller-retour: %v %+v", err, back)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, fileName))
	if bytes.Contains(raw, []byte("receive_dir")) || bytes.Contains(raw, []byte("DossierSecretElyon")) || bytes.Contains(raw, []byte("50123")) {
		t.Fatal("les parametres ne doivent pas etre lisibles dans le fichier")
	}
}

func TestSettingsInvalidAreNeverReplacedSilently(t *testing.T) {
	s, _ := openTest(t)
	bad := config.Default()
	bad.Network.Port = 1
	if err := s.SaveSettings(bad); err == nil {
		t.Fatal("des parametres invalides ne doivent pas etre enregistres")
	}
	if _, err := s.Get(settingsName); !errors.Is(err, ErrNotFound) {
		t.Fatal("rien ne doit etre ecrit")
	}
	s.Put(settingsName, []byte(`{"network":{"port":1}}`))
	var ve *config.ValidationError
	if _, err := s.LoadSettings(); !errors.As(err, &ve) {
		t.Fatalf("parametres stockes invalides: %v", err)
	}
	s.Put(settingsName, []byte(`pas du json`))
	if _, err := s.LoadSettings(); !errors.Is(err, config.ErrInvalidJSON) {
		t.Fatalf("parametres illisibles: %v", err)
	}
}

func TestPeerKeys(t *testing.T) {
	s, dir := openTest(t)
	key := make([]byte, crypto.KeySize)
	rand.Read(key)
	if err := s.PutKey(peerA, key); err != nil {
		t.Fatal(err)
	}
	got, err := reopen(t, dir).GetKey(peerA)
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("GetKey: %v", err)
	}
	if l := s.List(); len(l) != 1 || l[0] != "kmaster/"+peerA {
		t.Fatalf("liste: %v", l)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, fileName))
	if bytes.Contains(raw, key) || bytes.Contains(raw, []byte(hex.EncodeToString(key))) || bytes.Contains(raw, []byte(base64.StdEncoding.EncodeToString(key))) {
		t.Fatal("la cle ne doit pas apparaitre dans le fichier")
	}
	if err := s.DeleteKey(peerA); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetKey(peerA); !errors.Is(err, ErrNotFound) {
		t.Fatal("cle supprimee encore presente")
	}
}

func TestPeerKeyValidation(t *testing.T) {
	s, _ := openTest(t)
	for _, id := range []string{"", "pas-un-uuid", peerA + "x", "123e4567e89b12d3a456426614174000", "../../etc"} {
		if err := s.PutKey(id, make([]byte, 32)); !errors.Is(err, ErrInvalidPeerID) {
			t.Errorf("PutKey(%q): %v", id, err)
		}
		if _, err := s.GetKey(id); !errors.Is(err, ErrInvalidPeerID) {
			t.Errorf("GetKey(%q): %v", id, err)
		}
		if err := s.DeleteKey(id); !errors.Is(err, ErrInvalidPeerID) {
			t.Errorf("DeleteKey(%q): %v", id, err)
		}
	}
	for _, n := range []int{0, 16, 31, 33, 64} {
		if err := s.PutKey(peerA, make([]byte, n)); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("cle de %d octets: %v", n, err)
		}
	}
	if _, err := s.GetKey(peerA); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cle absente: %v", err)
	}
}

func TestDefaultDir(t *testing.T) {
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	got, err := DefaultDir()
	if err != nil || got != filepath.Join(base, "Elyon") {
		t.Fatalf("DefaultDir: %q %v", got, err)
	}
}

func TestOpenDefaultUnsupportedOutsideWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("DPAPI disponible")
	}
	if _, err := OpenDefault(); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("OpenDefault hors Windows: %v", err)
	}
}
