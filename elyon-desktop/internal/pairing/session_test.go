package pairing

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"

	"elyon/internal/store"
)

var _ KeyStore = (*store.Store)(nil)

const (
	devUUID  = "123e4567-e89b-12d3-a456-426614174000"
	peerUUID = "9b2c1d3e-4f56-4a78-8b9c-0d1e2f3a4b5c"
)

var baseTime = time.UnixMilli(1700000000000)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type fakeKS struct {
	mu    sync.Mutex
	keys  map[string][]byte
	calls int
	err   error
}

func newKS() *fakeKS { return &fakeKS{keys: map[string][]byte{}} }

func (k *fakeKS) PutKey(peer string, key []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.calls++
	if k.err != nil {
		return k.err
	}
	k.keys[peer] = append([]byte(nil), key...)
	return nil
}

type closeLog struct {
	mu     sync.Mutex
	states []State
}

func (l *closeLog) add(s State) {
	l.mu.Lock()
	l.states = append(l.states, s)
	l.mu.Unlock()
}

func (l *closeLog) get() []State {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]State(nil), l.states...)
}

func newSess(t *testing.T, c *fakeClock) (*Session, *closeLog) {
	t.Helper()
	log := &closeLog{}
	s, err := NewSession(Config{IP: "192.168.43.1", Port: 41234, DeviceUUID: devUUID, Now: c.Now, OnClose: log.add})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Cancel)
	return s, log
}

func offerOf(t *testing.T, s *Session) Offer {
	t.Helper()
	uri, err := s.URI()
	if err != nil {
		t.Fatal(err)
	}
	o, err := ParseURI(uri)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func allZero(b []byte) bool { return bytes.Equal(b, make([]byte, len(b))) }

func TestSessionHappyPath(t *testing.T) {
	c := &fakeClock{t: baseTime}
	s, log := newSess(t, c)
	o := offerOf(t, s)
	if o.IP != "192.168.43.1" || o.Port != 41234 || o.DeviceUUID != devUUID || len(o.Key) != 32 || len(o.Token) != 16 {
		t.Fatalf("offre incorrecte: %+v", o)
	}
	if !s.ExpiresAt().Equal(baseTime.Add(DefaultTTL)) || s.State() != StatePending {
		t.Fatal("la session doit expirer apres 60 s et etre en attente")
	}

	ks := newKS()
	if err := s.Pair(o.Token, peerUUID, ks); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ks.keys[peerUUID], o.Key) {
		t.Fatal("la cle enregistree doit etre celle du QR code")
	}
	if s.State() != StateUsed {
		t.Fatal("etat attendu : utilisee")
	}
	if got := log.get(); len(got) != 1 || got[0] != StateUsed {
		t.Fatalf("OnClose: %v", got)
	}
	if _, err := s.URI(); !errors.Is(err, ErrSessionClosed) {
		t.Fatalf("URI apres usage: %v", err)
	}
	if !allZero(s.key) || !allZero(s.token) {
		t.Fatal("les secrets doivent etre effaces apres l'appairage")
	}
	if err := s.Pair(o.Token, peerUUID, ks); !errors.Is(err, ErrSessionClosed) || ks.calls != 1 {
		t.Fatalf("le jeton est a usage unique: %v (appels %d)", err, ks.calls)
	}
}

func TestExpiryBoundaries(t *testing.T) {
	c := &fakeClock{t: baseTime}
	s, log := newSess(t, c)
	o := offerOf(t, s)
	c.Advance(DefaultTTL - time.Millisecond)
	if s.State() != StatePending {
		t.Fatal("expire trop tot")
	}
	c.Advance(time.Millisecond) // exactement 60 s
	if _, err := s.URI(); !errors.Is(err, ErrExpired) {
		t.Fatalf("URI apres 60 s: %v", err)
	}
	if s.State() != StateExpired || !allZero(s.key) || !allZero(s.token) {
		t.Fatal("la session expiree doit etre fermee et ses secrets effaces")
	}
	ks := newKS()
	if err := s.Pair(o.Token, peerUUID, ks); !errors.Is(err, ErrExpired) || ks.calls != 0 {
		t.Fatalf("appairage apres expiration: %v", err)
	}
	if got := log.get(); len(got) != 1 || got[0] != StateExpired {
		t.Fatalf("OnClose: %v", got)
	}

	c2 := &fakeClock{t: baseTime}
	s2, _ := newSess(t, c2)
	o2 := offerOf(t, s2)
	c2.Advance(DefaultTTL - time.Millisecond)
	if err := s2.Pair(o2.Token, peerUUID, newKS()); err != nil {
		t.Fatalf("appairage a 59,999 s: %v", err)
	}
}

func TestWrongTokensLockSession(t *testing.T) {
	c := &fakeClock{t: baseTime}
	s, log := newSess(t, c)
	o := offerOf(t, s)
	ks := newKS()
	bad := make([]byte, 16)
	if err := s.Pair(bad, peerUUID, ks); !errors.Is(err, ErrBadToken) {
		t.Fatalf("essai 1: %v", err)
	}
	if err := s.Pair(o.Token[:15], peerUUID, ks); !errors.Is(err, ErrBadToken) {
		t.Fatalf("essai 2 (jeton trop court): %v", err)
	}
	if err := s.Pair(nil, peerUUID, ks); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("essai 3: %v", err)
	}
	if err := s.Pair(o.Token, peerUUID, ks); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("le bon jeton doit etre refuse apres verrouillage: %v", err)
	}
	if ks.calls != 0 || s.State() != StateLocked || !allZero(s.key) || !allZero(s.token) {
		t.Fatal("session verrouillee : aucune cle enregistree, secrets effaces")
	}
	if got := log.get(); len(got) != 1 || got[0] != StateLocked {
		t.Fatalf("OnClose: %v", got)
	}
}

func TestInvalidPeerIDDoesNotBurnSession(t *testing.T) {
	c := &fakeClock{t: baseTime}
	s, _ := newSess(t, c)
	o := offerOf(t, s)
	ks := newKS()
	for i := 0; i < MaxAttempts+2; i++ {
		if err := s.Pair(o.Token, "pas-un-uuid", ks); !errors.Is(err, ErrInvalidPeerID) {
			t.Fatalf("identifiant invalide: %v", err)
		}
	}
	if s.State() != StatePending || ks.calls != 0 {
		t.Fatal("un identifiant invalide ne doit pas consommer la session")
	}
	if err := s.Pair(o.Token, peerUUID, ks); err != nil {
		t.Fatalf("appairage valide ensuite: %v", err)
	}
}

func TestKeyStoreFailureKeepsSessionPending(t *testing.T) {
	c := &fakeClock{t: baseTime}
	s, log := newSess(t, c)
	o := offerOf(t, s)
	failing := newKS()
	failing.err = errors.New("disque plein")
	err := s.Pair(o.Token, peerUUID, failing)
	if err == nil || !errors.Is(err, failing.err) {
		t.Fatalf("l'echec d'enregistrement doit etre signale: %v", err)
	}
	if s.State() != StatePending || len(log.get()) != 0 || allZero(s.key) {
		t.Fatal("la session doit rester en attente, secrets intacts")
	}
	good := newKS()
	if err := s.Pair(o.Token, peerUUID, good); err != nil || !bytes.Equal(good.keys[peerUUID], o.Key) {
		t.Fatalf("nouvel essai: %v", err)
	}
}

func TestCancel(t *testing.T) {
	c := &fakeClock{t: baseTime}
	s, log := newSess(t, c)
	o := offerOf(t, s)
	s.Cancel()
	s.Cancel()
	if s.State() != StateCancelled || !allZero(s.key) || !allZero(s.token) {
		t.Fatal("session annulee : secrets effaces")
	}
	if _, err := s.URI(); !errors.Is(err, ErrSessionClosed) {
		t.Fatalf("URI apres annulation: %v", err)
	}
	if err := s.Pair(o.Token, peerUUID, newKS()); !errors.Is(err, ErrSessionClosed) {
		t.Fatalf("appairage apres annulation: %v", err)
	}
	if got := log.get(); len(got) != 1 || got[0] != StateCancelled {
		t.Fatalf("OnClose doit etre appele une seule fois: %v", got)
	}

	s2, log2 := newSess(t, c)
	o2 := offerOf(t, s2)
	s2.Pair(o2.Token, peerUUID, newKS())
	s2.Cancel()
	if got := log2.get(); len(got) != 1 || got[0] != StateUsed {
		t.Fatalf("Cancel apres usage doit etre sans effet: %v", got)
	}
}

func TestOnCloseMayCallBackIntoSession(t *testing.T) {
	c := &fakeClock{t: baseTime}
	done := make(chan State, 1)
	var s *Session
	s, err := NewSession(Config{IP: "10.0.0.2", Port: 41234, DeviceUUID: devUUID, Now: c.Now, OnClose: func(st State) {
		done <- s.State() // ne doit pas bloquer : OnClose est appele hors verrou
	}})
	if err != nil {
		t.Fatal(err)
	}
	s.Cancel()
	select {
	case st := <-done:
		if st != StateCancelled {
			t.Fatalf("etat vu dans le rappel: %v", st)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("interblocage dans OnClose")
	}
}

func TestTimerClosesSessionOnItsOwn(t *testing.T) {
	done := make(chan State, 1)
	s, err := NewSession(Config{IP: "10.0.0.2", Port: 41234, DeviceUUID: devUUID, TTL: 50 * time.Millisecond, OnClose: func(st State) { done <- st }})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case st := <-done:
		if st != StateExpired {
			t.Fatalf("etat: %v", st)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("le minuteur n'a pas ferme la session")
	}
	if !allZero(s.key) || !allZero(s.token) {
		t.Fatal("les secrets doivent etre effaces a l'expiration")
	}
}
