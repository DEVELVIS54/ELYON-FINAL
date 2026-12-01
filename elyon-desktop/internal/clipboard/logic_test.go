package clipboard

import (
	"bytes"
	"encoding/hex"
	"errors"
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

func TestFingerprint(t *testing.T) {
	got := Fingerprint([]byte("abc"))
	want := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if hex.EncodeToString(got[:]) != want {
		t.Fatalf("SHA-256 de abc incorrect: %x", got)
	}
	if Fingerprint([]byte("a")) == Fingerprint([]byte("b")) {
		t.Fatal("deux contenus differents ne doivent pas avoir la meme empreinte")
	}
}

func TestAntiEchoDefaultWindow(t *testing.T) {
	if a := NewAntiEcho(0, nil); a.window != 400*time.Millisecond {
		t.Fatalf("fenetre par defaut %v, attendu 400ms", a.window)
	}
}

func TestAntiEchoWindowBoundaries(t *testing.T) {
	c := &fakeClock{t: baseTime}
	a := NewAntiEcho(DefaultEchoWindow, c.Now)
	h := Fingerprint([]byte("distant"))
	a.Suppress(h)

	c.Advance(399 * time.Millisecond)
	if !a.ShouldIgnore(h) || !a.ShouldIgnore(h) {
		t.Fatal("l'evenement doit etre ignore pendant la fenetre (et plusieurs fois)")
	}
	c.Advance(time.Millisecond) // 400 ms exactement
	if a.ShouldIgnore(h) {
		t.Fatal("le verrou doit etre leve apres 400 ms")
	}
	if a.ShouldIgnore(h) {
		t.Fatal("le verrou ne doit pas se rearmer tout seul")
	}
}

func TestAntiEchoNewCopyLiftsLock(t *testing.T) {
	c := &fakeClock{t: baseTime}
	a := NewAntiEcho(DefaultEchoWindow, c.Now)
	remote, manual := Fingerprint([]byte("distant")), Fingerprint([]byte("copie manuelle"))
	a.Suppress(remote)

	if a.ShouldIgnore(manual) {
		t.Fatal("une autre copie ne doit pas etre ignoree")
	}
	if a.ShouldIgnore(remote) {
		t.Fatal("une nouvelle copie manuelle doit lever le verrou immediatement")
	}
}

func TestAntiEchoMultipleHashesAndReset(t *testing.T) {
	c := &fakeClock{t: baseTime}
	a := NewAntiEcho(DefaultEchoWindow, c.Now)
	text, html := Fingerprint([]byte("texte")), Fingerprint([]byte("<b>texte</b>"))
	a.Suppress(text, html)
	if !a.ShouldIgnore(html) || !a.ShouldIgnore(text) {
		t.Fatal("les deux empreintes doivent etre ignorees")
	}
	a.Reset()
	if a.ShouldIgnore(text) {
		t.Fatal("Reset doit desarmer le verrou")
	}
	if a.ShouldIgnore(Fingerprint([]byte("rien"))) {
		t.Fatal("sans verrou, rien n'est ignore")
	}
}

func TestAntiEchoRearm(t *testing.T) {
	c := &fakeClock{t: baseTime}
	a := NewAntiEcho(DefaultEchoWindow, c.Now)
	h1, h2 := Fingerprint([]byte("un")), Fingerprint([]byte("deux"))
	a.Suppress(h1)
	c.Advance(300 * time.Millisecond)
	a.Suppress(h2) // nouvelle injection : remplace la precedente et relance la fenetre
	c.Advance(300 * time.Millisecond)
	if a.ShouldIgnore(h1) {
		t.Fatal("l'ancienne empreinte ne doit plus etre ignoree")
	}
	a.Suppress(h2)
	c.Advance(300 * time.Millisecond)
	if !a.ShouldIgnore(h2) {
		t.Fatal("la fenetre doit repartir a chaque injection")
	}
}

func TestAntiEchoConcurrent(t *testing.T) {
	a := NewAntiEcho(0, nil)
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			h := Fingerprint([]byte{byte(w)})
			for i := 0; i < 200; i++ {
				a.Suppress(h)
				a.ShouldIgnore(h)
				if i%50 == 0 {
					a.Reset()
				}
			}
		}(w)
	}
	wg.Wait()
}

func TestIsSensitive(t *testing.T) {
	zero := []byte{0, 0, 0, 0}
	one := []byte{1, 0, 0, 0}
	cases := []struct {
		name    string
		formats []Format
		want    bool
	}{
		{"aucun format", nil, false},
		{"texte seul", []Format{{Name: "CF_UNICODETEXT"}}, false},
		{"exclusion du suivi", []Format{{Name: FormatExcludeFromMonitor}}, true},
		{"exclusion, casse differente", []Format{{Name: "excludeclipboardcontentfrommonitorprocessing"}}, true},
		{"viewer ignore (KeePass)", []Format{{Name: FormatViewerIgnore}}, true},
		{"historique interdit (0)", []Format{{Name: FormatCanIncludeHistory, Data: zero}}, true},
		{"historique autorise (1)", []Format{{Name: FormatCanIncludeHistory, Data: one}}, false},
		{"historique sans donnees", []Format{{Name: FormatCanIncludeHistory}}, true},
		{"historique donnees trop courtes", []Format{{Name: FormatCanIncludeHistory, Data: []byte{1, 0}}}, true},
		{"cloud interdit (0)", []Format{{Name: FormatCanUploadToCloud, Data: zero}}, true},
		{"cloud autorise (1)", []Format{{Name: FormatCanUploadToCloud, Data: one}}, false},
		{"melange autorise puis exclusion", []Format{{Name: FormatCanIncludeHistory, Data: one}, {Name: FormatExcludeFromMonitor}}, true},
		{"plusieurs formats ordinaires", []Format{{Name: "CF_TEXT"}, {Name: "HTML Format"}, {Name: "CF_UNICODETEXT"}}, false},
	}
	for _, tc := range cases {
		if got := IsSensitive(tc.formats); got != tc.want {
			t.Errorf("%s: obtenu %v, attendu %v", tc.name, got, tc.want)
		}
	}
}

func TestCFHTMLRoundTrip(t *testing.T) {
	fragments := []string{"<p>Bonjour</p>", "<b>é à ñ 日本</b>", "", "<td>1</td><td>2</td>"}
	for _, f := range fragments {
		b := BuildCFHTML([]byte(f))
		got, err := ExtractCFHTMLFragment(b)
		if err != nil || string(got) != f {
			t.Fatalf("aller-retour en echec pour %q: %q %v", f, got, err)
		}
		head := b
		if len(head) > 1024 {
			head = head[:1024]
		}
		endHTML, ok := headerOffset(head, "EndHTML:")
		if !ok || endHTML != len(b) {
			t.Fatalf("EndHTML=%d, attendu %d", endHTML, len(b))
		}
		startHTML, _ := headerOffset(head, "StartHTML:")
		if !bytes.HasPrefix(b[startHTML:], []byte("<html>")) {
			t.Fatal("StartHTML ne pointe pas sur <html>")
		}
	}
}

func TestCFHTMLWindowsSample(t *testing.T) {
	sample := "Version:0.9\r\nStartHTML:0000000105\r\nEndHTML:0000000186\r\nStartFragment:0000000141\r\nEndFragment:0000000150\r\n" +
		"<html>\r\n<body>\r\n<!--StartFragment--><b>hi</b><!--EndFragment-->\r\n</body>\r\n</html>"
	got, err := ExtractCFHTMLFragment([]byte(sample))
	if err != nil || string(got) != "<b>hi</b>" {
		t.Fatalf("extraction incorrecte: %q %v", got, err)
	}
}

func TestCFHTMLFallbackToMarkers(t *testing.T) {
	bad := []string{
		"Version:0.9\r\nStartFragment:0000009999\r\nEndFragment:0000000001\r\n<html><!--StartFragment--><i>x</i><!--EndFragment--></html>",
		"Version:0.9\r\nStartFragment:abc\r\nEndFragment:def\r\n<!--StartFragment--><i>x</i><!--EndFragment-->",
		"<html><!--StartFragment--><i>x</i><!--EndFragment--></html>",
		"Version:0.9\r\nStartFragment:99999999999999\r\nEndFragment:0000000010\r\n<!--StartFragment--><i>x</i><!--EndFragment-->",
	}
	for _, s := range bad {
		got, err := ExtractCFHTMLFragment([]byte(s))
		if err != nil || string(got) != "<i>x</i>" {
			t.Fatalf("repli sur les marqueurs en echec pour %q: %q %v", s, got, err)
		}
	}
}

func TestCFHTMLInvalid(t *testing.T) {
	for _, s := range []string{"", "pas du html", "<!--StartFragment-->sans fin", "<!--EndFragment--> avant <!--StartFragment-->"} {
		if _, err := ExtractCFHTMLFragment([]byte(s)); !errors.Is(err, ErrBadCFHTML) {
			t.Fatalf("%q devrait etre refuse, obtenu %v", s, err)
		}
	}
}

func TestCFHTMLThenSanitize(t *testing.T) {
	raw := BuildCFHTML([]byte(`<p onclick="x()">ok</p><script>alert(1)</script><img src="http://track/p.gif">`))
	frag, err := ExtractCFHTMLFragment(raw)
	if err != nil {
		t.Fatal(err)
	}
	out, err := SanitizeHTML(frag)
	if err != nil || string(out) != "<p>ok</p>" {
		t.Fatalf("chaine complete incorrecte: %q %v", out, err)
	}
}
