package net

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// fakeDialer enregistre les adresses essayees et repond selon une table.
type fakeDialer struct {
	mu     sync.Mutex
	calls  []string
	result map[string]error // nil = succes
	ts     *testServer
	key    []byte
	t      *testing.T
}

func (f *fakeDialer) dial(ctx context.Context, addr string) (*Conn, error) {
	f.mu.Lock()
	f.calls = append(f.calls, addr)
	err, known := f.result[addr]
	f.mu.Unlock()
	if !known {
		return nil, errors.New("connexion refusee")
	}
	if err != nil {
		return nil, err
	}
	return Dial(ctx, f.ts.addr, dialCfg(f.key, nil))
}

func (f *fakeDialer) history() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func TestReconnectorLastAddrThenMDNS(t *testing.T) {
	ts, key := pairedServer(t, nil)
	f := &fakeDialer{ts: ts, key: key, t: t, result: map[string]error{"192.168.1.20:41234": nil}}
	connected := make(chan string, 4)
	r := &Reconnector{
		Dial:     f.dial,
		LastAddr: "192.168.1.10:41234", // ancienne adresse : refusee
		Lookup: func(context.Context) ([]string, error) {
			return []string{"192.168.1.10:41234", "192.168.1.20:41234"}, nil
		},
		OnConnected: func(c *Conn, addr string) { connected <- addr },
		MinBackoff:  10 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()

	if a := <-connected; a != "192.168.1.20:41234" {
		t.Fatalf("adresse mDNS attendue, obtenu %s", a)
	}
	h := f.history()
	if len(h) != 2 || h[0] != "192.168.1.10:41234" || h[1] != "192.168.1.20:41234" {
		t.Fatalf("ordre des essais incorrect (derniere adresse, puis mDNS sans doublon) : %v", h)
	}
	// Coupure par le PC : reconnexion immediate sur la nouvelle derniere adresse.
	sc := waitConn(t, ts.ev.connect)
	sc.Close()
	if a := <-connected; a != "192.168.1.20:41234" {
		t.Fatalf("reconnexion sur la derniere adresse attendue, obtenu %s", a)
	}
	if h := f.history(); h[len(h)-1] != "192.168.1.20:41234" || len(h) != 3 {
		t.Fatalf("la reconnexion doit commencer par la derniere adresse : %v", h)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("context.Canceled attendu, obtenu %v", err)
	}
}

func TestReconnectorStopsOnPermanentError(t *testing.T) {
	r := &Reconnector{
		Dial:     func(context.Context, string) (*Conn, error) { return nil, ErrUnknownPeer },
		LastAddr: "10.0.0.1:41234",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := r.Run(ctx); !errors.Is(err, ErrUnknownPeer) {
		t.Fatalf("ErrUnknownPeer attendu, obtenu %v", err)
	}
}

func TestReconnectorBackoffAndKick(t *testing.T) {
	var mu sync.Mutex
	var times []time.Time
	r := &Reconnector{
		Dial: func(context.Context, string) (*Conn, error) {
			mu.Lock()
			times = append(times, time.Now())
			mu.Unlock()
			return nil, errors.New("injoignable")
		},
		LastAddr:   "10.0.0.1:41234",
		MinBackoff: 40 * time.Millisecond,
		MaxBackoff: 160 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	time.Sleep(700 * time.Millisecond)
	mu.Lock()
	n := len(times)
	gaps := make([]time.Duration, 0, n)
	for i := 1; i < n; i++ {
		gaps = append(gaps, times[i].Sub(times[i-1]))
	}
	mu.Unlock()
	// 40, 80, 160, 160... (+/- 20 %) : entre 4 et 8 essais en 700 ms.
	if n < 4 || n > 8 {
		t.Fatalf("nombre d'essais inattendu : %d (%v)", n, gaps)
	}
	for _, g := range gaps {
		if g > 250*time.Millisecond {
			t.Fatalf("attente superieure au plafond : %v", gaps)
		}
	}
	// Kick : nouvel essai sans attendre le plafond.
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	before := len(times)
	mu.Unlock()
	r.Kick()
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	after := len(times)
	mu.Unlock()
	if after <= before {
		t.Fatal("Kick doit relancer un essai immediatement")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestReconnectorNothingToTry(t *testing.T) {
	r := &Reconnector{Dial: func(context.Context, string) (*Conn, error) { t.Fatal("aucun appel attendu"); return nil, nil }}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := r.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
