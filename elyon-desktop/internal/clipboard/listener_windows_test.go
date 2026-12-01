//go:build windows

package clipboard

import (
	"os"
	"testing"
	"time"
)

// Ces tests manipulent le VRAI presse-papiers Windows : ils sont ignores sauf
// si la variable d'environnement ELYON_CLIPBOARD_TEST vaut 1.
func requireClipboardTests(t *testing.T) {
	t.Helper()
	if os.Getenv("ELYON_CLIPBOARD_TEST") != "1" {
		t.Skip("definir ELYON_CLIPBOARD_TEST=1 pour tester le vrai presse-papiers")
	}
}

func newTestListener(t *testing.T, echo *AntiEcho) (*Listener, chan Event) {
	t.Helper()
	events := make(chan Event, 16)
	l := NewListener(func(e Event) { events <- e }, echo)
	if err := l.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(l.Stop)
	return l, events
}

func waitEvent(ch chan Event, d time.Duration) (Event, bool) {
	select {
	case e := <-ch:
		return e, true
	case <-time.After(d):
		return Event{}, false
	}
}

func textItem(s string) clipItem {
	return clipItem{cfUnicodeText, utf16Bytes(utf8ToUTF16Z([]byte(s)))}
}

func (l *Listener) setRaw(t *testing.T, items ...clipItem) {
	t.Helper()
	if err := l.submit(items, nil); err != nil {
		t.Fatalf("ecriture directe: %v", err)
	}
}

func TestListenerReceivesLocalCopy(t *testing.T) {
	requireClipboardTests(t)
	l, events := newTestListener(t, nil)
	l.setRaw(t, textItem("Bonjour é à 日本 😀"))
	ev, ok := waitEvent(events, 3*time.Second)
	if !ok {
		t.Fatal("aucun evenement recu")
	}
	if string(ev.Text) != "Bonjour é à 日本 😀" || ev.Seq == 0 {
		t.Fatalf("evenement incorrect: %q seq=%d", ev.Text, ev.Seq)
	}
}

func TestListenerEchoSuppression(t *testing.T) {
	requireClipboardTests(t)
	l, events := newTestListener(t, nil)
	if err := l.Write([]byte("injecte depuis le telephone"), nil); err != nil {
		t.Fatal(err)
	}
	if ev, ok := waitEvent(events, 700*time.Millisecond); ok {
		t.Fatalf("l'ecriture d'Elyon ne doit pas revenir comme un evenement: %q", ev.Text)
	}
	l.setRaw(t, textItem("copie manuelle apres le verrou"))
	ev, ok := waitEvent(events, 3*time.Second)
	if !ok || string(ev.Text) != "copie manuelle apres le verrou" {
		t.Fatalf("la copie manuelle doit etre transmise: ok=%v %q", ok, ev.Text)
	}
}

func TestListenerNewCopyLiftsEchoLock(t *testing.T) {
	requireClipboardTests(t)
	l, events := newTestListener(t, nil)
	if err := l.Write([]byte("injecte"), nil); err != nil {
		t.Fatal(err)
	}
	l.setRaw(t, textItem("copie immediate"))
	ev, ok := waitEvent(events, 3*time.Second)
	if !ok || string(ev.Text) != "copie immediate" {
		t.Fatalf("la copie immediate doit lever le verrou: ok=%v %q", ok, ev.Text)
	}
}

func TestListenerWriteRoundTrip(t *testing.T) {
	requireClipboardTests(t)
	// Fenetre anti-echo quasi nulle : on voit ce que Write a vraiment ecrit.
	l, events := newTestListener(t, NewAntiEcho(time.Nanosecond, nil))
	err := l.Write([]byte("texte é 😀\x00coupe"), []byte(`<b onclick="x()">gras</b><script>bad()</script>`))
	if err != nil {
		t.Fatal(err)
	}
	ev, ok := waitEvent(events, 3*time.Second)
	if !ok {
		t.Fatal("aucun evenement recu")
	}
	if string(ev.Text) != "texte é 😀" {
		t.Fatalf("texte relu: %q", ev.Text)
	}
	if string(ev.HTML) != "<b>gras</b>" {
		t.Fatalf("html relu: %q", ev.HTML)
	}
}

func TestListenerHTMLIsSanitized(t *testing.T) {
	requireClipboardTests(t)
	l, events := newTestListener(t, nil)
	cf := append(BuildCFHTML([]byte(`<p onclick="x()">ok</p><script>bad()</script><img src="http://track/p.gif">`)), 0)
	l.setRaw(t, textItem("ok"), clipItem{registerFormat("HTML Format"), cf})
	ev, ok := waitEvent(events, 3*time.Second)
	if !ok {
		t.Fatal("aucun evenement recu")
	}
	if string(ev.Text) != "ok" || string(ev.HTML) != "<p>ok</p>" {
		t.Fatalf("texte=%q html=%q", ev.Text, ev.HTML)
	}
}

func TestListenerIgnoresSensitiveContent(t *testing.T) {
	requireClipboardTests(t)
	l, events := newTestListener(t, nil)

	zero := []byte{0, 0, 0, 0}
	one := []byte{1, 0, 0, 0}
	ignored := [][]clipItem{
		{textItem("mot de passe 1"), {registerFormat(FormatExcludeFromMonitor), zero}},
		{textItem("mot de passe 2"), {registerFormat(FormatViewerIgnore), zero}},
		{textItem("mot de passe 3"), {registerFormat(FormatCanIncludeHistory), zero}},
		{textItem("mot de passe 4"), {registerFormat(FormatCanUploadToCloud), zero}},
	}
	for i, items := range ignored {
		l.setRaw(t, items...)
		if ev, ok := waitEvent(events, 500*time.Millisecond); ok {
			t.Fatalf("contenu sensible %d transmis: %q", i+1, ev.Text)
		}
	}
	l.setRaw(t, textItem("autorise"), clipItem{registerFormat(FormatCanIncludeHistory), one})
	ev, ok := waitEvent(events, 3*time.Second)
	if !ok || string(ev.Text) != "autorise" {
		t.Fatalf("un contenu autorise doit passer: ok=%v %q", ok, ev.Text)
	}
}

func TestListenerLifecycle(t *testing.T) {
	requireClipboardTests(t)
	if err := NewListener(nil, nil).Write(nil, nil); err != ErrNothingToWrite {
		t.Fatalf("ecriture vide: %v", err)
	}
	l := NewListener(func(Event) {}, nil)
	if err := l.Write([]byte("x"), nil); err != ErrNotRunning {
		t.Fatalf("ecriture avant demarrage: %v", err)
	}
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	if err := l.Start(); err != ErrAlreadyStarted {
		t.Fatalf("double demarrage: %v", err)
	}
	l.Stop()
	l.Stop() // sans effet
	if err := l.Write([]byte("x"), nil); err != ErrNotRunning {
		t.Fatalf("ecriture apres arret: %v", err)
	}
	if err := l.Start(); err != nil {
		t.Fatalf("redemarrage: %v", err)
	}
	l.Stop()
}
