package pairing

import (
	"bytes"
	"crypto/rand"
	"errors"
	"regexp"
	"sync"
	"testing"

	"elyon/internal/crypto"
	"elyon/internal/store"
)

func TestSessionsAreIndependent(t *testing.T) {
	c := &fakeClock{t: baseTime}
	keys := map[string]bool{}
	tokens := map[string]bool{}
	for i := 0; i < 50; i++ {
		s, _ := newSess(t, c)
		o := offerOf(t, s)
		if len(o.Key) != 32 || len(o.Token) != 16 || allZero(o.Key) || allZero(o.Token) {
			t.Fatal("cle ou jeton invalide")
		}
		if keys[string(o.Key)] || tokens[string(o.Token)] {
			t.Fatal("cle ou jeton reutilise entre deux sessions")
		}
		keys[string(o.Key)], tokens[string(o.Token)] = true, true
	}
}

func TestConfigValidation(t *testing.T) {
	good := Config{IP: "192.168.1.5", Port: 41234, DeviceUUID: devUUID}
	cases := map[string]func(*Config){
		"ip vide":       func(c *Config) { c.IP = "" },
		"ip invalide":   func(c *Config) { c.IP = "x.y.z" },
		"port 80":       func(c *Config) { c.Port = 80 },
		"port 70000":    func(c *Config) { c.Port = 70000 },
		"uuid invalide": func(c *Config) { c.DeviceUUID = "abc" },
		"uuid vide":     func(c *Config) { c.DeviceUUID = "" },
	}
	for name, mutate := range cases {
		cfg := good
		mutate(&cfg)
		if _, err := NewSession(cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("%s: %v", name, err)
		}
	}
	s, err := NewSession(good)
	if err != nil {
		t.Fatal(err)
	}
	s.Cancel()
}

func TestConcurrentPairOnlyOneWins(t *testing.T) {
	c := &fakeClock{t: baseTime}
	s, _ := newSess(t, c)
	o := offerOf(t, s)
	ks := newKS()
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins, closed := 0, 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.Pair(o.Token, peerUUID, ks)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, ErrSessionClosed):
				closed++
			default:
				t.Errorf("erreur inattendue: %v", err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 || closed != 15 || ks.calls != 1 {
		t.Fatalf("gagnants=%d refus=%d appels=%d", wins, closed, ks.calls)
	}
}

func TestConcurrentWrongTokensStopAtLimit(t *testing.T) {
	c := &fakeClock{t: baseTime}
	s, _ := newSess(t, c)
	var wg sync.WaitGroup
	var mu sync.Mutex
	bad := 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.Pair(make([]byte, 16), peerUUID, newKS())
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, ErrBadToken) {
				bad++
			}
		}()
	}
	wg.Wait()
	if bad != MaxAttempts-1 || s.State() != StateLocked {
		t.Fatalf("essais refuses avant verrouillage: %d (attendu %d), etat %v", bad, MaxAttempts-1, s.State())
	}
}

type aesProtector struct{ aead *crypto.AEAD }

func (p aesProtector) Protect(plaintext, entropy []byte) ([]byte, error) {
	nonce := make([]byte, crypto.NonceSize)
	rand.Read(nonce)
	ct, err := p.aead.Seal(nonce, plaintext, entropy)
	return append(nonce, ct...), err
}

func (p aesProtector) Unprotect(blob, entropy []byte) ([]byte, error) {
	return p.aead.Open(blob[:crypto.NonceSize], blob[crypto.NonceSize:], entropy)
}

func TestPairWithRealStore(t *testing.T) {
	aead, _ := crypto.NewAEAD(bytes.Repeat([]byte{9}, 32))
	st, err := store.Open(t.TempDir(), aesProtector{aead})
	if err != nil {
		t.Fatal(err)
	}
	c := &fakeClock{t: baseTime}
	s, _ := newSess(t, c)
	o := offerOf(t, s)
	if err := s.Pair(o.Token, peerUUID, st); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetKey(peerUUID)
	if err != nil || !bytes.Equal(got, o.Key) {
		t.Fatalf("la cle du coffre doit etre celle du QR code: %v", err)
	}
}

func TestNewUUID(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		u, err := NewUUID()
		if err != nil || !re.MatchString(u) {
			t.Fatalf("UUID invalide: %q %v", u, err)
		}
		if seen[u] {
			t.Fatal("UUID en double")
		}
		seen[u] = true
	}
}
