package net

import (
	"bytes"
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"elyon/internal/crypto"
	"elyon/internal/pairing"
	"elyon/internal/protocol"
)

const (
	pcUUID    = "123e4567-e89b-12d3-a456-426614174000"
	phoneUUID = "9b2c1d3e-4f56-4a78-8b9c-0d1e2f3a4b5c"
)

var _ KeyStore = (*memKS)(nil)
var _ PairingSession = (*pairing.Session)(nil)

// memKS est un coffre en memoire.
type memKS struct {
	mu   sync.Mutex
	keys map[string][]byte
}

func newMemKS() *memKS { return &memKS{keys: map[string][]byte{}} }

func (k *memKS) PutKey(id string, key []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.keys[id] = append([]byte(nil), key...)
	return nil
}

func (k *memKS) GetKey(id string) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.keys[id]
	if !ok {
		return nil, errors.New("introuvable")
	}
	return append([]byte(nil), v...), nil
}

func (k *memKS) get(id string) []byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.keys[id]
}

// event regroupe ce que le serveur a signale.
type events struct {
	connect    chan *Conn
	paired     chan bool
	msgs       chan *protocol.Message
	disconnect chan error
}

func newEvents() *events {
	return &events{
		connect: make(chan *Conn, 16), paired: make(chan bool, 16),
		msgs: make(chan *protocol.Message, 1024), disconnect: make(chan error, 16),
	}
}

var fastTimeouts = Timeouts{Handshake: 2 * time.Second, Ping: 100 * time.Millisecond, Idle: 600 * time.Millisecond, Write: time.Second}

type testServer struct {
	*Server
	ks   *memKS
	ev   *events
	addr string
	mu   sync.Mutex
	sess PairingSession
}

func (ts *testServer) setPairing(s PairingSession) {
	ts.mu.Lock()
	ts.sess = s
	ts.mu.Unlock()
}

func startServer(t *testing.T, mod func(*ServerConfig)) *testServer {
	t.Helper()
	ts := &testServer{ks: newMemKS(), ev: newEvents()}
	cfg := ServerConfig{
		DeviceUUID: pcUUID,
		Keys:       ts.ks,
		Pairing: func() PairingSession {
			ts.mu.Lock()
			defer ts.mu.Unlock()
			return ts.sess
		},
		OnConnect:    func(c *Conn, p bool) { ts.ev.connect <- c; ts.ev.paired <- p },
		OnMessage:    func(c *Conn, m *protocol.Message) { ts.ev.msgs <- m },
		OnDisconnect: func(c *Conn, err error) { ts.ev.disconnect <- err },
		Timeouts:     fastTimeouts,
	}
	if mod != nil {
		mod(&cfg)
	}
	s, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ts.Server = s
	ts.addr = ln.Addr().String()
	served := make(chan error, 1)
	go func() { served <- s.Serve(ln) }()
	t.Cleanup(func() {
		s.Close()
		if err := <-served; !errors.Is(err, ErrServerClosed) {
			t.Errorf("Serve doit renvoyer ErrServerClosed, pas %v", err)
		}
	})
	return ts
}

func newPairingSession(t *testing.T) (*pairing.Session, pairing.Offer) {
	t.Helper()
	s, err := pairing.NewSession(pairing.Config{IP: "127.0.0.1", Port: 41234, DeviceUUID: pcUUID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Cancel)
	uri, err := s.URI()
	if err != nil {
		t.Fatal(err)
	}
	o, err := pairing.ParseURI(uri)
	if err != nil {
		t.Fatal(err)
	}
	return s, o
}

func dialCfg(key, token []byte) DialConfig {
	return DialConfig{DeviceUUID: phoneUUID, PeerUUID: pcUUID, Key: key, Token: token, Timeouts: fastTimeouts}
}

func dial(t *testing.T, addr string, cfg DialConfig) (*Conn, error) {
	t.Helper()
	c, err := Dial(context.Background(), addr, cfg)
	if c != nil {
		t.Cleanup(func() { c.Close() })
	}
	return c, err
}

// pairedServer renvoie un serveur qui connait deja le telephone (cle aleatoire).
func pairedServer(t *testing.T, mod func(*ServerConfig)) (*testServer, []byte) {
	t.Helper()
	ts := startServer(t, mod)
	key, _ := crypto.GenerateKey()
	ts.ks.PutKey(phoneUUID, key)
	return ts, key
}

func waitErr(t *testing.T, ch <-chan error, d time.Duration) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(d):
		t.Fatal("delai depasse")
		return nil
	}
}

func waitConn(t *testing.T, ch <-chan *Conn) *Conn {
	t.Helper()
	select {
	case c := <-ch:
		return c
	case <-time.After(3 * time.Second):
		t.Fatal("aucune connexion etablie")
		return nil
	}
}

func waitMsg(t *testing.T, ch <-chan *protocol.Message) *protocol.Message {
	t.Helper()
	select {
	case m := <-ch:
		return m
	case <-time.After(3 * time.Second):
		t.Fatal("aucun message recu")
		return nil
	}
}

func expectClosed(t *testing.T, c net.Conn) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var b [64]byte
	for {
		_, err := c.Read(b[:])
		if err == nil {
			continue
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			t.Fatal("la connexion devait etre fermee par le serveur")
		}
		return
	}
}

func allZero(b []byte) bool { return bytes.Equal(b, make([]byte, len(b))) }
