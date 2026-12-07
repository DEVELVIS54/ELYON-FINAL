package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"elyon/internal/clipboard"
	"elyon/internal/config"
	"elyon/internal/history"
	"elyon/internal/protocol"
	"elyon/internal/ui"
)

func newTestBackend(t *testing.T) (*uiBackend, *App, *fakeClip, *history.History, []*fakePeer) {
	t.Helper()
	app, clip, hist, peers := newTestApp(t, nil)
	b := &uiBackend{d: uiDeps{
		App: app, History: hist, DeviceUUID: pcUUID, Port: 41234,
		Started:   time.UnixMilli(1),
		Paired:    func() []string { return []string{phoneB, phoneA} },
		Connected: func() map[string]string { return map[string]string{phoneB: "192.168.1.5:5000"} },
		Addresses: func() []string { return []string{"192.168.1.42"} },
		Home:      func() (string, error) { return `C:\Users\test`, nil },
	}}
	return b, app, clip, hist, peers
}

func TestUseHistoryItemRestoresAndBroadcasts(t *testing.T) {
	_, app, clip, hist, peers := newTestBackend(t)
	app.OnLocalCopy(clipboard.Event{Text: []byte("premier")})
	app.OnLocalCopy(clipboard.Event{Text: []byte("second")})
	l := hist.List()
	oldest := l[len(l)-1].ID
	for _, p := range peers {
		p.got = nil
	}
	changes := 0
	app.cfg.OnChange = func() { changes++ }
	if err := app.UseHistoryItem(oldest); err != nil {
		t.Fatal(err)
	}
	if string(clip.text) != "premier" || clip.writes != 1 {
		t.Fatalf("presse-papiers : %q (%d ecritures)", clip.text, clip.writes)
	}
	want, _, _ := clipboard.EncodePayload([]byte("premier"), nil)
	for _, p := range peers {
		if len(p.got) != 1 || p.got[0].t != protocol.TypeClipText || !bytes.Equal(p.got[0].payload, want) {
			t.Fatalf("%s a recu %+v", p.id, p.got)
		}
	}
	l = hist.List()
	if len(l) != 2 {
		t.Fatalf("pas de doublon attendu : %d elements", len(l))
	}
	got, _ := hist.Get(l[0].ID)
	if !bytes.Equal(got.Data, want) {
		t.Fatal("l'element reutilise doit devenir le plus recent")
	}
	if changes == 0 {
		t.Fatal("OnChange doit etre appele")
	}
	if err := app.UseHistoryItem("inconnu"); !errors.Is(err, history.ErrNotFound) {
		t.Fatalf("element inconnu : %v", err)
	}
}

func TestUseHistoryItemPausedStaysLocal(t *testing.T) {
	_, app, clip, hist, peers := newTestBackend(t)
	app.OnLocalCopy(clipboard.Event{Text: []byte("abc")})
	for _, p := range peers {
		p.got = nil
	}
	app.SetPaused(true)
	if err := app.UseHistoryItem(hist.List()[0].ID); err != nil {
		t.Fatal(err)
	}
	if string(clip.text) != "abc" {
		t.Fatal("l'element doit etre remis dans le presse-papiers du PC")
	}
	for _, p := range peers {
		if len(p.got) != 0 {
			t.Fatal("rien ne doit partir pendant la pause")
		}
	}
}

func TestBackendState(t *testing.T) {
	b, app, _, _, _ := newTestBackend(t)
	app.SetPaused(true)
	st := b.State()
	if st.Port != 41234 || st.DeviceID != pcUUID || !st.Paused || st.Connected != 1 {
		t.Fatalf("etat : %+v", st)
	}
	if len(st.Peers) != 2 || st.Peers[0].ID != phoneB || !st.Peers[0].Connected || st.Peers[1].Connected {
		t.Fatalf("telephones : %+v", st.Peers)
	}
	if st.ReceiveDir == "" || !strings.Contains(st.ReceiveDir, "Elyon") {
		t.Fatalf("dossier de reception : %q", st.ReceiveDir)
	}
	if st.HistoryTTL != "1h" || st.HistoryMax != 10 || st.Direction != "both" {
		t.Fatalf("parametres : %+v", st)
	}
}

func TestBackendHistoryPreview(t *testing.T) {
	b, app, _, hist, _ := newTestBackend(t)
	hist.SetTTL(time.Hour)
	app.OnLocalCopy(clipboard.Event{Text: []byte("ligne 1\r\nligne 2")})
	app.OnMessage(&fakePeer{id: phoneA}, protocol.TypeClipText, mustPayload(t, strings.Repeat("x", 400)))
	h := b.History()
	if len(h) != 2 {
		t.Fatalf("%d elements", len(h))
	}
	if h[0].Origin != "phone" || h[0].Sender != phoneA || !h[0].Truncated || len([]rune(h[0].Preview)) != ui.PreviewRunes {
		t.Fatalf("element du telephone : %+v", h[0])
	}
	if h[1].Origin != "pc" || h[1].Preview != "ligne 1\nligne 2" || h[1].Kind != "text" {
		t.Fatalf("element du PC : %+v", h[1])
	}
	if h[1].ExpiresAtMs == 0 {
		t.Fatal("l'expiration doit etre indiquee (duree de vie de 1 h)")
	}
	if err := b.DeleteHistory(h[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := b.DeleteHistory(h[0].ID); !errors.Is(err, ui.ErrNotFound) {
		t.Fatalf("double suppression : %v", err)
	}
	if err := b.UseHistory("absent"); !errors.Is(err, ui.ErrNotFound) {
		t.Fatalf("utiliser un absent : %v", err)
	}
	b.ClearHistory()
	if len(b.History()) != 0 {
		t.Fatal("historique non vide")
	}
}

func mustPayload(t *testing.T, s string) []byte {
	t.Helper()
	p, _, err := clipboard.EncodePayload([]byte(s), nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBackendSettings(t *testing.T) {
	b, app, _, _, _ := newTestBackend(t)
	var saved *config.Settings
	b.d.SaveSettings = func(s config.Settings) error { saved = &s; return nil }
	s := app.Settings()
	s.Security.HistoryTTL = config.TTL15Minutes
	res, err := b.SaveSettings(s)
	if err != nil || res.RestartRequired || saved == nil || app.Settings().Security.HistoryTTL != config.TTL15Minutes {
		t.Fatalf("enregistrement : %+v %v", res, err)
	}
	s.Network.Port = 50000
	if res, _ := b.SaveSettings(s); !res.RestartRequired {
		t.Fatal("un changement de port demande un redemarrage")
	}
	s.Network.Port = 1
	var ue *ui.UserError
	if _, err := b.SaveSettings(s); !errors.As(err, &ue) {
		t.Fatalf("port invalide : %v", err)
	}
	b.d.SaveSettings = func(config.Settings) error { return errors.New("disque") }
	s.Network.Port = 41234
	before := app.Settings()
	if _, err := b.SaveSettings(s); !errors.As(err, &ue) || app.Settings() != before {
		t.Fatal("un echec d'enregistrement ne doit pas changer les parametres en cours")
	}
}

func TestBackendPairing(t *testing.T) {
	b, app, _, _, _ := newTestBackend(t)
	if p := b.CurrentPairing(); p.Active {
		t.Fatal("aucune session au depart")
	}
	if _, err := b.StartPairing(); err == nil {
		t.Fatal("sans fonction d'appairage, une erreur est attendue")
	}
	b.d.StartPairing = func() error {
		_, err := app.StartPairing("192.168.1.42", 41234, pcUUID)
		return err
	}
	p, err := b.StartPairing()
	if err != nil || !p.Active || p.Size < 21 || len(p.Modules) != p.Size*p.Size {
		t.Fatalf("appairage : %+v %v", p, err)
	}
	if d := time.Until(time.UnixMilli(p.ExpiresAtMs)); d <= 0 || d > 61*time.Second {
		t.Fatalf("expiration dans %v", d)
	}
	if strings.Trim(p.Modules, "01") != "" {
		t.Fatal("modules : seuls 0 et 1 sont permis")
	}
	b.CancelPairing()
	if b.CurrentPairing().Active || app.Pairing() {
		t.Fatal("annulation sans effet")
	}
}
