package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"elyon/internal/clipboard"
	"elyon/internal/config"
	"elyon/internal/history"
	"elyon/internal/pairing"
	"elyon/internal/protocol"
	"elyon/internal/transfer"
)

type sent struct {
	t       protocol.FrameType
	payload []byte
}

type fakePeer struct {
	id  string
	err error
	mu  sync.Mutex
	got []sent
}

func (p *fakePeer) PeerUUID() string { return p.id }

func (p *fakePeer) Send(t protocol.FrameType, payload []byte) error {
	if p.err != nil {
		return p.err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = append(p.got, sent{t, append([]byte(nil), payload...)})
	return nil
}

type fakeClip struct {
	text, html []byte
	writes     int
	err        error
}

func (c *fakeClip) Write(text, html []byte) error {
	if c.err != nil {
		return c.err
	}
	c.writes++
	c.text, c.html = append([]byte(nil), text...), append([]byte(nil), html...)
	return nil
}

const (
	phoneA = "11111111-1111-4111-8111-111111111111"
	phoneB = "22222222-2222-4222-8222-222222222222"
	pcUUID = "33333333-3333-4333-8333-333333333333"
)

func newTestApp(t *testing.T, mutate func(*config.Settings)) (*App, *fakeClip, *history.History, []*fakePeer) {
	t.Helper()
	s := config.Default()
	if mutate != nil {
		mutate(&s)
	}
	clip := &fakeClip{}
	hist := history.New(history.Config{})
	t.Cleanup(hist.Close)
	peers := []*fakePeer{{id: phoneA}, {id: phoneB}}
	n := 0
	app := NewApp(AppConfig{
		Settings:  s,
		Clipboard: clip,
		History:   hist,
		Peers: func() []Peer {
			out := make([]Peer, len(peers))
			for i, p := range peers {
				out[i] = p
			}
			return out
		},
		NewID: func() (string, error) {
			n++
			return "id-" + string(rune('a'+n)), nil
		},
		Now: func() time.Time { return time.UnixMilli(1700000000000) },
	})
	return app, clip, hist, peers
}

func TestLocalCopyGoesToEveryPhone(t *testing.T) {
	app, _, hist, peers := newTestApp(t, nil)
	n := app.OnLocalCopy(clipboard.Event{Text: []byte("bonjour"), HTML: []byte("<b>bonjour</b>")})
	if n != 2 {
		t.Fatalf("envoye a %d telephones, 2 attendus", n)
	}
	want, _, _ := clipboard.EncodePayload([]byte("bonjour"), []byte("<b>bonjour</b>"))
	for _, p := range peers {
		if len(p.got) != 1 || p.got[0].t != protocol.TypeClipRichText || !bytes.Equal(p.got[0].payload, want) {
			t.Fatalf("%s a recu %+v", p.id, p.got)
		}
	}
	l := hist.List()
	if len(l) != 1 || l[0].Origin != history.OriginLocal || l[0].Kind != history.KindRichText {
		t.Fatalf("historique : %+v", l)
	}
}

func TestLocalCopyWithoutRichText(t *testing.T) {
	app, _, _, peers := newTestApp(t, func(s *config.Settings) { s.Sync.RichText = false })
	app.OnLocalCopy(clipboard.Event{Text: []byte("abc"), HTML: []byte("<i>abc</i>")})
	if got := peers[0].got; len(got) != 1 || got[0].t != protocol.TypeClipText || string(got[0].payload) != "abc" {
		t.Fatalf("recu %+v", got)
	}
	// Seulement du HTML et pas de texte : rien a envoyer.
	if n := app.OnLocalCopy(clipboard.Event{HTML: []byte("<i>x</i>")}); n != 0 {
		t.Fatalf("envoye %d fois", n)
	}
}

func TestPauseAndDirection(t *testing.T) {
	for _, tc := range []struct {
		name          string
		dir           config.Direction
		paused        bool
		toPhone, toPC bool
	}{
		{"both", config.DirBoth, false, true, true},
		{"pc-to-phone", config.DirPCToPhone, false, true, false},
		{"phone-to-pc", config.DirPhoneToPC, false, false, true},
		{"pause", config.DirBoth, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, clip, _, peers := newTestApp(t, func(s *config.Settings) { s.Sync.Direction = tc.dir })
			app.SetPaused(tc.paused)
			sentN := app.OnLocalCopy(clipboard.Event{Text: []byte("pc")})
			if (sentN > 0) != tc.toPhone {
				t.Fatalf("PC vers telephone : %d envois", sentN)
			}
			app.OnMessage(peers[0], protocol.TypeClipText, []byte("tel"))
			if (clip.writes > 0) != tc.toPC {
				t.Fatalf("telephone vers PC : %d ecritures", clip.writes)
			}
			// Le relais vers l'autre telephone suit la direction PC vers telephone.
			relayed := 0
			for _, s := range peers[1].got {
				if string(s.payload) == "tel" {
					relayed++
				}
			}
			if want := tc.toPC && tc.toPhone; (relayed == 1) != want {
				t.Fatalf("relais : %d", relayed)
			}
			for _, s := range peers[0].got {
				if string(s.payload) == "tel" {
					t.Fatal("la copie est renvoyee a son expediteur")
				}
			}
		})
	}
}

func TestTogglePause(t *testing.T) {
	app, _, _, _ := newTestApp(t, nil)
	if !app.TogglePause() || !app.Paused() || app.TogglePause() || app.Paused() {
		t.Fatal("TogglePause incoherent")
	}
}

func TestRemoteRichClip(t *testing.T) {
	payload, rich, err := clipboard.EncodePayload([]byte("salut"), []byte("<b>salut</b>"))
	if err != nil || !rich {
		t.Fatal(err)
	}
	app, clip, hist, peers := newTestApp(t, nil)
	app.OnMessage(peers[0], protocol.TypeClipRichText, payload)
	if string(clip.text) != "salut" || string(clip.html) != "<b>salut</b>" {
		t.Fatalf("presse-papiers : %q %q", clip.text, clip.html)
	}
	if l := hist.List(); len(l) != 1 || l[0].Origin != history.OriginRemote || l[0].SenderID != phoneA {
		t.Fatalf("historique : %+v", l)
	}
	if got := peers[1].got; len(got) != 1 || got[0].t != protocol.TypeClipRichText || !bytes.Equal(got[0].payload, payload) {
		t.Fatalf("relais : %+v", got)
	}

	// Texte enrichi desactive : seul le texte est ecrit et relaye.
	app2, clip2, _, peers2 := newTestApp(t, func(s *config.Settings) { s.Sync.RichText = false })
	app2.OnMessage(peers2[0], protocol.TypeClipRichText, payload)
	if string(clip2.text) != "salut" || len(clip2.html) != 0 {
		t.Fatalf("presse-papiers : %q %q", clip2.text, clip2.html)
	}
	if got := peers2[1].got; len(got) != 1 || got[0].t != protocol.TypeClipText || string(got[0].payload) != "salut" {
		t.Fatalf("relais : %+v", got)
	}
}

func TestRemoteInvalidOrUnsupported(t *testing.T) {
	app, clip, hist, peers := newTestApp(t, nil)
	var logs []string
	app.cfg.Logf = func(f string, _ ...any) { logs = append(logs, f) }
	app.OnMessage(peers[0], protocol.TypeClipText, []byte{0xff, 0xfe})        // UTF-8 invalide
	app.OnMessage(peers[0], protocol.TypeClipRichText, []byte{0, 0, 0, 9, 1}) // longueur fausse
	app.OnMessage(peers[0], protocol.TypeFileOffer, []byte("x"))
	if clip.writes != 0 || hist.Len() != 0 || len(peers[1].got) != 0 {
		t.Fatal("un message invalide a ete pris en compte")
	}
	if len(logs) != 3 {
		t.Fatalf("journaux : %v", logs)
	}
}

type fakeFiles struct{ got []protocol.FrameType }

func (f *fakeFiles) Handle(_ transfer.Peer, t protocol.FrameType, _ []byte) bool {
	f.got = append(f.got, t)
	return true
}

func TestFileFramesGoToTransfer(t *testing.T) {
	app, clip, _, peers := newTestApp(t, nil)
	files := &fakeFiles{}
	app.cfg.Files = files
	app.SetPaused(true) // la pause ne concerne que le presse-papiers
	for _, ft := range []protocol.FrameType{protocol.TypeFileOffer, protocol.TypeFileBlock,
		protocol.TypeFileEnd, protocol.TypeFileAccept, protocol.TypeFileCancel} {
		app.OnMessage(peers[0], ft, []byte("x"))
	}
	if len(files.got) != 5 || clip.writes != 0 {
		t.Fatalf("trames transmises : %v", files.got)
	}
}

func TestClipboardWriteFailureIsNotRelayed(t *testing.T) {
	app, clip, hist, peers := newTestApp(t, nil)
	clip.err = errors.New("occupe")
	app.OnMessage(peers[0], protocol.TypeClipText, []byte("x"))
	if hist.Len() != 0 || len(peers[1].got) != 0 {
		t.Fatal("copie relayee malgre l'echec d'ecriture")
	}
}

func TestSendFailureSkipsPeer(t *testing.T) {
	app, _, _, peers := newTestApp(t, nil)
	peers[0].err = errors.New("coupe")
	if n := app.OnLocalCopy(clipboard.Event{Text: []byte("x")}); n != 1 {
		t.Fatalf("%d envois reussis, 1 attendu", n)
	}
}

func TestSetSettings(t *testing.T) {
	app, _, _, peers := newTestApp(t, nil)
	s := app.Settings()
	s.Sync.Direction = config.DirPhoneToPC
	app.SetSettings(s)
	if app.OnLocalCopy(clipboard.Event{Text: []byte("x")}) != 0 || len(peers[0].got) != 0 {
		t.Fatal("les nouveaux parametres ne sont pas appliques")
	}
}

type memKeys map[string][]byte

func (m memKeys) PutKey(id string, k []byte) error { m[id] = append([]byte(nil), k...); return nil }

func TestPairingLifecycle(t *testing.T) {
	var mu sync.Mutex
	var closed []pairing.State
	app := NewApp(AppConfig{OnPairingClosed: func(s pairing.State) {
		mu.Lock()
		closed = append(closed, s)
		mu.Unlock()
	}})
	if app.PairingSession() != nil || app.Pairing() {
		t.Fatal("session ouverte au demarrage")
	}
	qr, err := app.StartPairing("192.168.1.20", 41234, pcUUID)
	if err != nil || qr == nil || qr.Size == 0 {
		t.Fatalf("StartPairing : %v", err)
	}
	first := app.PairingSession()
	if first == nil || !app.Pairing() {
		t.Fatal("pas de session")
	}
	// Un second appairage annule le premier.
	if _, err := app.StartPairing("192.168.1.20", 41234, pcUUID); err != nil {
		t.Fatal(err)
	}
	if app.PairingSession() == first {
		t.Fatal("la session n'a pas ete remplacee")
	}
	if first.(*pairing.Session).State() != pairing.StateCancelled {
		t.Fatal("la premiere session n'est pas annulee")
	}
	app.CancelPairing()
	if app.PairingSession() != nil || app.Pairing() {
		t.Fatal("session encore ouverte")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(closed) != 2 || closed[0] != pairing.StateCancelled || closed[1] != pairing.StateCancelled {
		t.Fatalf("fermetures : %v", closed)
	}
}

func TestPairingSuccessClearsSession(t *testing.T) {
	done := make(chan pairing.State, 1)
	app := NewApp(AppConfig{OnPairingClosed: func(s pairing.State) { done <- s }})
	if _, err := app.StartPairing("192.168.1.20", 41234, pcUUID); err != nil {
		t.Fatal(err)
	}
	sess := app.PairingSession().(*pairing.Session)
	uri, err := sess.URI()
	if err != nil {
		t.Fatal(err)
	}
	offer, err := pairing.ParseURI(uri)
	if err != nil {
		t.Fatal(err)
	}
	keys := memKeys{}
	if err := sess.Pair(offer.Token, phoneA, keys); err != nil {
		t.Fatal(err)
	}
	if s := <-done; s != pairing.StateUsed {
		t.Fatalf("etat %v", s)
	}
	if app.Pairing() || len(keys[phoneA]) != 32 {
		t.Fatal("appairage incomplet")
	}
}

func TestPairedPeers(t *testing.T) {
	got := PairedPeers([]string{"device-uuid", "kmaster/" + phoneA, "kmaster/", "settings", "kmaster/" + phoneB})
	if len(got) != 2 || got[0] != phoneA || got[1] != phoneB {
		t.Fatalf("%v", got)
	}
}

func TestLimitWriter(t *testing.T) {
	var b bytes.Buffer
	w := &limitWriter{w: &b, left: 5}
	if n, err := w.Write([]byte("abc")); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := w.Write([]byte("defgh")); n != 5 || err != nil {
		t.Fatal(n, err)
	}
	if n, _ := w.Write([]byte("ijk")); n != 3 || b.String() != "abcde" {
		t.Fatalf("%d %q", n, b.String())
	}
}

func TestWithoutPath(t *testing.T) {
	_, err := os.Open("/dossier/secret/introuvable.txt")
	if got := withoutPath(err).Error(); strings.Contains(got, "secret") || !strings.HasPrefix(got, "open") {
		t.Fatalf("%q", got)
	}
	if withoutPath(errors.New("x")).Error() != "x" {
		t.Fatal("erreur modifiee")
	}
}

func TestShortID(t *testing.T) {
	if shortID(phoneA) != "11111111" || shortID("abc") != "abc" {
		t.Fatal("shortID")
	}
}
