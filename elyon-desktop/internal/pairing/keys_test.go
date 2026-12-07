package pairing

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"elyon/internal/crypto"
)

func TestSessionKeysMatchQRKey(t *testing.T) {
	c := &fakeClock{t: baseTime}
	s, _ := newSess(t, c)
	o := offerOf(t, s)
	salt := bytes.Repeat([]byte{5}, 32)

	got, err := s.SessionKeys(salt)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := crypto.DeriveSessionKeys(o.Key, salt)
	if !bytes.Equal(got.PCToAndroid, want.PCToAndroid) || !bytes.Equal(got.AndroidToPC, want.AndroidToPC) {
		t.Fatal("les cles doivent venir de la K_master du QR code")
	}
	if s.State() != StatePending {
		t.Fatal("SessionKeys ne doit pas fermer la session")
	}
	if _, err := s.SessionKeys(salt[:4]); !errors.Is(err, crypto.ErrSaltSize) {
		t.Fatal("sel trop court accepte")
	}
	if err := s.Pair(o.Token, peerUUID, newKS()); err != nil {
		t.Fatal("SessionKeys ne doit pas consommer le jeton:", err)
	}
	if _, err := s.SessionKeys(salt); !errors.Is(err, ErrSessionClosed) {
		t.Fatal("session utilisee : SessionKeys doit echouer")
	}
}

func TestSessionKeysExpired(t *testing.T) {
	c := &fakeClock{t: baseTime}
	s, log := newSess(t, c)
	c.Advance(DefaultTTL + time.Millisecond)
	if _, err := s.SessionKeys(bytes.Repeat([]byte{5}, 32)); !errors.Is(err, ErrExpired) {
		t.Fatal("session expiree : ErrExpired attendu")
	}
	if st := log.get(); len(st) != 1 || st[0] != StateExpired {
		t.Fatalf("OnClose doit signaler l'expiration une fois: %v", st)
	}
}
