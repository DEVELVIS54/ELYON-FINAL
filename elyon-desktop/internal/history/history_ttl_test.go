package history

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestLazyExpiryAndZeroing(t *testing.T) {
	h, c := newTest(Config{TTL: time.Hour})
	defer h.Close()
	_ = h.Add(textItem("a", "ephemere"))
	buf := h.rawData("a")

	c.Advance(59*time.Minute + 59*time.Second)
	if h.Len() != 1 {
		t.Fatal("element expire trop tot")
	}
	c.Advance(time.Second) // exactement 1 heure
	if h.Len() != 0 {
		t.Fatal("element non expire apres le TTL")
	}
	if !allZero(buf) {
		t.Fatal("element expire non efface")
	}
}

func TestSetTTL(t *testing.T) {
	h, c := newTest(Config{TTL: time.Hour})
	defer h.Close()
	_ = h.Add(textItem("a", "un"))
	c.Advance(20 * time.Minute)
	_ = h.Add(textItem("b", "deux"))

	h.SetTTL(TTL15Minutes) // "a" a 20 min : expire. "b" a 0 min : reste.
	l := h.List()
	if len(l) != 1 || l[0].ID != "b" {
		t.Fatalf("SetTTL doit effacer les elements deja expires: %+v", l)
	}
	h.SetTTL(TTLNone)
	c.Advance(1000 * time.Hour)
	if h.Len() != 1 {
		t.Fatal("sans TTL, rien ne doit expirer")
	}
	if !h.List()[0].ExpiresAt.IsZero() {
		t.Fatal("ExpiresAt doit etre nul sans TTL")
	}
	h.SetTTL(-5 * time.Second) // negatif = pas d'expiration
	if h.cfg.TTL != 0 {
		t.Fatal("TTL negatif doit etre ramene a 0")
	}
}

func TestPurgeExpired(t *testing.T) {
	h, c := newTest(Config{TTL: time.Minute})
	defer h.Close()
	_ = h.Add(textItem("a", "un"))
	_ = h.Add(textItem("b", "deux"))
	c.Advance(2 * time.Minute)
	if n := h.PurgeExpired(); n != 2 {
		t.Fatalf("PurgeExpired=%d, attendu 2", n)
	}
	if n := h.PurgeExpired(); n != 0 {
		t.Fatalf("PurgeExpired=%d, attendu 0", n)
	}
}

func TestTimerExpiresWithoutAnyAccess(t *testing.T) {
	h := New(Config{TTL: 40 * time.Millisecond}) // horloge reelle
	defer h.Close()
	_ = h.Add(textItem("a", "doit disparaitre seul"))
	buf := h.rawData("a")

	deadline := time.Now().Add(3 * time.Second)
	for h.rawLen() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("le minuteur n'a pas efface l'element")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !allZero(buf) {
		t.Fatal("le minuteur n'a pas efface le tampon")
	}
}

func TestTimerReschedulesForRemainingItems(t *testing.T) {
	h := New(Config{TTL: 120 * time.Millisecond})
	defer h.Close()
	_ = h.Add(textItem("a", "premier"))
	time.Sleep(70 * time.Millisecond)
	_ = h.Add(textItem("b", "second"))

	deadline := time.Now().Add(3 * time.Second)
	for h.rawLen() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("les deux elements auraient du expirer l'un apres l'autre")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCloseClearsAndRejects(t *testing.T) {
	h, _ := newTest(DefaultConfig())
	_ = h.Add(textItem("a", "un"))
	buf := h.rawData("a")
	h.Close()
	h.Close() // idempotent
	if !allZero(buf) || h.Len() != 0 {
		t.Fatal("Close doit tout effacer")
	}
	if err := h.Add(textItem("b", "deux")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Add apres Close: %v", err)
	}
	h.SetTTL(time.Minute) // sans effet, sans panique
	if h.timer != nil {
		t.Fatal("aucun minuteur ne doit rester apres Close")
	}
}

func TestConcurrentUse(t *testing.T) {
	h := New(Config{TTL: 5 * time.Millisecond})
	defer h.Close()
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				id := fmt.Sprintf("w%d-%d", w, i)
				_ = h.Add(textItem(id, id))
				_ = h.List()
				_, _ = h.Get(id)
				if i%7 == 0 {
					h.Remove(id)
				}
				if i%25 == 0 {
					h.PurgeExpired()
				}
			}
		}(w)
	}
	wg.Wait()
	if h.Len() > 10 {
		t.Fatalf("la limite de 10 elements est depassee: %d", h.Len())
	}
}
