package clipboard

import (
	"bytes"
	"strings"
	"testing"
)

func TestNormalizeText(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"simple", "Bonjour", "Bonjour"},
		{"coupe au NUL", "abc\x00def", "abc"},
		{"UTF-8 invalide", "a\xffb", "a\uFFFDb"},
		{"vide", "", ""},
		{"accents", "é à 日本 😀", "é à 日本 😀"},
	}
	for _, tc := range cases {
		if got := string(NormalizeText([]byte(tc.in))); got != tc.want {
			t.Errorf("%s: obtenu %q, attendu %q", tc.name, got, tc.want)
		}
	}
}

func TestUTF16RoundTrip(t *testing.T) {
	for _, s := range []string{"", "Bonjour", "é à ñ", "日本語", "emoji 😀 fin", "ligne1\r\nligne2"} {
		u := utf8ToUTF16Z([]byte(s))
		if u[len(u)-1] != 0 {
			t.Fatalf("%q: pas de zero final", s)
		}
		if got := string(utf16ToUTF8(u)); got != s {
			t.Fatalf("aller-retour %q -> %q", s, got)
		}
	}
	if got := string(utf16ToUTF8([]uint16{'a', 'b', 0, 'c'})); got != "ab" {
		t.Fatalf("doit s'arreter au zero: %q", got)
	}
	if got := string(utf16ToUTF8([]uint16{'a', 0xD800, 'b'})); got != "a\uFFFDb" {
		t.Fatalf("demi-paire isolee: %q", got)
	}
	if got := string(utf16ToUTF8([]uint16{'a', 'b'})); got != "ab" {
		t.Fatalf("sans zero final: %q", got)
	}
}

func cf(fragment string) []byte { return BuildCFHTML([]byte(fragment)) }

func TestEventFromRaw(t *testing.T) {
	big := bytes.Repeat([]byte("a"), MaxTextBytes+1)
	cases := []struct {
		name     string
		raw      Raw
		wantOK   bool
		wantText string
		wantHTML string
	}{
		{"texte seul", Raw{Text: []byte("Bonjour")}, true, "Bonjour", ""},
		{"html seul assaini", Raw{CFHTML: cf(`<p onclick="x()">ok</p><script>bad()</script>`)}, true, "", "<p>ok</p>"},
		{"texte et html", Raw{Text: []byte("ok"), CFHTML: cf(`<b>ok</b>`)}, true, "ok", "<b>ok</b>"},
		{"vide", Raw{}, false, "", ""},
		{"texte vide apres NUL", Raw{Text: []byte("\x00abc")}, false, "", ""},
		{"html invalide ignore, texte garde", Raw{Text: []byte("ok"), CFHTML: []byte("pas du cf_html")}, true, "ok", ""},
		{"html entierement retire", Raw{CFHTML: cf(`<script>bad()</script>`)}, false, "", ""},
		{"texte trop gros", Raw{Text: big}, false, "", ""},
		{"texte trop gros, html valide", Raw{Text: big, CFHTML: cf(`<i>x</i>`)}, true, "", "<i>x</i>"},
		{"contenu sensible", Raw{Text: []byte("motdepasse"), Formats: []Format{{Name: FormatExcludeFromMonitor}}}, false, "", ""},
		{"historique interdit", Raw{Text: []byte("secret"), Formats: []Format{{Name: FormatCanIncludeHistory, Data: []byte{0, 0, 0, 0}}}}, false, "", ""},
		{"historique autorise", Raw{Text: []byte("normal"), Formats: []Format{{Name: FormatCanIncludeHistory, Data: []byte{1, 0, 0, 0}}}}, true, "normal", ""},
	}
	for _, tc := range cases {
		ev, ok := EventFromRaw(tc.raw)
		if ok != tc.wantOK {
			t.Errorf("%s: ok=%v, attendu %v", tc.name, ok, tc.wantOK)
			continue
		}
		if string(ev.Text) != tc.wantText || string(ev.HTML) != tc.wantHTML {
			t.Errorf("%s: texte=%q html=%q, attendu %q et %q", tc.name, ev.Text, ev.HTML, tc.wantText, tc.wantHTML)
		}
	}
}

func TestEventFingerprintPrefersText(t *testing.T) {
	both := Event{Text: []byte("t"), HTML: []byte("<b>t</b>")}
	if both.Fingerprint() != Fingerprint([]byte("t")) {
		t.Fatal("l'empreinte doit venir du texte quand il existe")
	}
	htmlOnly := Event{HTML: []byte("<b>t</b>")}
	if htmlOnly.Fingerprint() != Fingerprint([]byte("<b>t</b>")) {
		t.Fatal("sans texte, l'empreinte vient du HTML")
	}
}

// Scenario complet : on injecte un element distant, puis l'evenement local qui
// en resulte doit etre ignore, tandis qu'une autre copie ne l'est pas.
func TestEchoScenarioWithEvents(t *testing.T) {
	remote := NormalizeText([]byte("texte venu du telephone\x00reste ignore"))
	echo := NewAntiEcho(0, nil)
	echo.Suppress(Fingerprint(remote))

	ev, ok := EventFromRaw(Raw{Text: []byte("texte venu du telephone")})
	if !ok || !echo.ShouldIgnore(ev.Fingerprint()) {
		t.Fatal("l'evenement provoque par notre propre injection doit etre ignore")
	}
	manual, _ := EventFromRaw(Raw{Text: []byte("autre copie")})
	if echo.ShouldIgnore(manual.Fingerprint()) {
		t.Fatal("une autre copie ne doit pas etre ignoree")
	}
	if strings.Contains(string(remote), "reste") {
		t.Fatal("NormalizeText doit couper au NUL")
	}
}
