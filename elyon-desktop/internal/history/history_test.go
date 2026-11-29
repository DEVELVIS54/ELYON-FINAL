package history

import (
	"bytes"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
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

func newTest(cfg Config) (*History, *fakeClock) {
	c := &fakeClock{t: baseTime}
	return newWithClock(cfg, c.Now), c
}

func textItem(id, data string) Item {
	return Item{ID: id, Kind: KindText, Origin: OriginLocal, SenderID: "dev", Data: []byte(data), TimestampMs: baseTime.UnixMilli()}
}

func allZero(b []byte) bool {
	return bytes.Equal(b, make([]byte, len(b)))
}

// rawLen compte les elements sans declencher d'expiration paresseuse.
func (h *History) rawLen() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.items)
}

// rawData renvoie le tampon interne d'un element (pour verifier l'effacement).
func (h *History) rawData(id string) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.items {
		if e.id == id {
			return e.data
		}
	}
	return nil
}

func TestDefaultConfig(t *testing.T) {
	c := DefaultConfig()
	if c.MaxItems != 10 || c.MaxItemBytes != 1<<20 || c.MaxTotalBytes != 5<<20 || c.TTL != time.Hour {
		t.Fatalf("configuration par defaut inattendue: %+v", c)
	}
	h := New(Config{})
	defer h.Close()
	if h.cfg.MaxItems != 10 || h.cfg.MaxItemBytes != 1<<20 || h.cfg.MaxTotalBytes != 5<<20 || h.cfg.TTL != 0 {
		t.Fatalf("normalisation inattendue: %+v", h.cfg)
	}
}

func TestAddListOrder(t *testing.T) {
	h, _ := newTest(DefaultConfig())
	defer h.Close()
	for i := 1; i <= 3; i++ {
		if err := h.Add(textItem(fmt.Sprint("id", i), fmt.Sprint("texte", i))); err != nil {
			t.Fatal(err)
		}
	}
	l := h.List()
	if len(l) != 3 || l[0].ID != "id3" || l[1].ID != "id2" || l[2].ID != "id1" {
		t.Fatalf("ordre inattendu: %+v", l)
	}
	if l[0].Size != len("texte3") || l[0].Kind != KindText || l[0].Origin != OriginLocal || l[0].SenderID != "dev" {
		t.Fatalf("metadonnees inattendues: %+v", l[0])
	}
	if !l[0].ExpiresAt.Equal(baseTime.Add(time.Hour)) {
		t.Fatalf("expiration inattendue: %v", l[0].ExpiresAt)
	}
	if h.Len() != 3 || h.Size() != 18 {
		t.Fatalf("Len=%d Size=%d", h.Len(), h.Size())
	}
}

func TestMaxItemsEvictsOldestAndZeroes(t *testing.T) {
	h, _ := newTest(DefaultConfig())
	defer h.Close()
	_ = h.Add(textItem("old", "le plus ancien"))
	oldBuf := h.rawData("old")
	for i := 0; i < 10; i++ {
		if err := h.Add(textItem(fmt.Sprint("n", i), fmt.Sprint("contenu ", i))); err != nil {
			t.Fatal(err)
		}
	}
	if h.Len() != 10 {
		t.Fatalf("Len=%d, attendu 10", h.Len())
	}
	if _, err := h.Get("old"); !errors.Is(err, ErrNotFound) {
		t.Fatal("le plus ancien aurait du etre evince")
	}
	if !allZero(oldBuf) {
		t.Fatal("le tampon de l'element evince n'est pas efface")
	}
}

func TestMaxTotalBytesEviction(t *testing.T) {
	h, _ := newTest(Config{MaxItems: 10, MaxItemBytes: 100, MaxTotalBytes: 250, TTL: time.Hour})
	defer h.Close()
	for i := 1; i <= 3; i++ {
		if err := h.Add(Item{ID: fmt.Sprint("i", i), Kind: KindText, Origin: OriginLocal, Data: bytes.Repeat([]byte{byte(i)}, 100)}); err != nil {
			t.Fatal(err)
		}
	}
	if h.Len() != 2 || h.Size() != 200 {
		t.Fatalf("Len=%d Size=%d, attendu 2 elements et 200 octets", h.Len(), h.Size())
	}
	if _, err := h.Get("i1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("i1 aurait du etre evince")
	}
}

func TestRejectsInvalidItems(t *testing.T) {
	h, _ := newTest(Config{MaxItemBytes: 10, MaxTotalBytes: 100, TTL: time.Hour})
	defer h.Close()
	cases := []struct {
		name string
		item Item
		want error
	}{
		{"id vide", Item{Kind: KindText, Origin: OriginLocal, Data: []byte("a")}, ErrInvalidID},
		{"type invalide", Item{ID: "x", Kind: 0, Origin: OriginLocal, Data: []byte("a")}, ErrInvalidKind},
		{"type inconnu", Item{ID: "x", Kind: 9, Origin: OriginLocal, Data: []byte("a")}, ErrInvalidKind},
		{"origine invalide", Item{ID: "x", Kind: KindText, Origin: 0, Data: []byte("a")}, ErrInvalidOrigin},
		{"vide", Item{ID: "x", Kind: KindText, Origin: OriginLocal}, ErrEmptyItem},
		{"trop gros", Item{ID: "x", Kind: KindText, Origin: OriginLocal, Data: make([]byte, 11)}, ErrItemTooLarge},
	}
	for _, tc := range cases {
		if err := h.Add(tc.item); !errors.Is(err, tc.want) {
			t.Fatalf("%s: erreur %v, attendu %v", tc.name, err, tc.want)
		}
	}
	if h.Len() != 0 {
		t.Fatal("un element refuse ne doit pas etre stocke")
	}
}

func TestItemLargerThanTotalRejected(t *testing.T) {
	h, _ := newTest(Config{MaxItemBytes: 500, MaxTotalBytes: 100, TTL: time.Hour})
	defer h.Close()
	_ = h.Add(textItem("keep", "garde"))
	if err := h.Add(Item{ID: "big", Kind: KindText, Origin: OriginLocal, Data: make([]byte, 200)}); !errors.Is(err, ErrItemTooLarge) {
		t.Fatal("element superieur au total accepte")
	}
	if h.Len() != 1 {
		t.Fatal("les elements existants ne doivent pas etre evinces par un ajout refuse")
	}
}

func TestCopySemantics(t *testing.T) {
	h, _ := newTest(DefaultConfig())
	defer h.Close()
	in := []byte("secret")
	_ = h.Add(Item{ID: "a", Kind: KindText, Origin: OriginLocal, Data: in})
	in[0] = 'X' // modifier l'entree ne doit pas toucher l'historique
	got, err := h.Get("a")
	if err != nil || string(got.Data) != "secret" {
		t.Fatalf("Add doit copier ses donnees: %v %q", err, got.Data)
	}
	got.Data[0] = 'Y' // modifier la sortie ne doit pas toucher l'historique
	again, _ := h.Get("a")
	if string(again.Data) != "secret" {
		t.Fatal("Get doit renvoyer une copie")
	}
}

func TestDuplicateContentAndIDReplaced(t *testing.T) {
	h, _ := newTest(DefaultConfig())
	defer h.Close()
	_ = h.Add(textItem("a", "meme texte"))
	_ = h.Add(textItem("b", "autre"))
	oldBuf := h.rawData("a")
	_ = h.Add(textItem("c", "meme texte")) // meme contenu : remplace "a"
	l := h.List()
	if len(l) != 2 || l[0].ID != "c" || l[1].ID != "b" {
		t.Fatalf("doublon de contenu mal gere: %+v", l)
	}
	if !allZero(oldBuf) {
		t.Fatal("l'ancien doublon n'est pas efface")
	}
	_ = h.Add(textItem("b", "contenu modifie")) // meme ID : remplace "b"
	l = h.List()
	if len(l) != 2 || l[0].ID != "b" || l[1].ID != "c" {
		t.Fatalf("doublon d'ID mal gere: %+v", l)
	}
	// Meme contenu mais type different : pas un doublon.
	_ = h.Add(Item{ID: "d", Kind: KindRichText, Origin: OriginRemote, Data: []byte("contenu modifie")})
	if h.Len() != 3 {
		t.Fatalf("Len=%d, attendu 3", h.Len())
	}
}

func TestRemoveAndClearZero(t *testing.T) {
	h, _ := newTest(DefaultConfig())
	defer h.Close()
	_ = h.Add(textItem("a", "un"))
	_ = h.Add(textItem("b", "deux"))
	_ = h.Add(textItem("c", "trois"))
	bufA, bufB, bufC := h.rawData("a"), h.rawData("b"), h.rawData("c")

	if !h.Remove("b") || h.Remove("b") || h.Remove("zzz") {
		t.Fatal("Remove doit renvoyer true une seule fois, false sinon")
	}
	if !allZero(bufB) {
		t.Fatal("element supprime non efface")
	}
	if h.Len() != 2 || h.Size() != len("un")+len("trois") {
		t.Fatalf("Len=%d Size=%d", h.Len(), h.Size())
	}
	h.Clear()
	if h.Len() != 0 || h.Size() != 0 || !allZero(bufA) || !allZero(bufC) {
		t.Fatal("Clear doit tout effacer")
	}
	if _, err := h.Get("a"); !errors.Is(err, ErrNotFound) {
		t.Fatal("Get apres Clear doit echouer")
	}
}
