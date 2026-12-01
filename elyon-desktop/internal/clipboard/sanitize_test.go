package clipboard

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"time"
)

func san(t *testing.T, in string) string {
	t.Helper()
	out, err := SanitizeHTML([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestSanitizeCases(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"texte simple", `Bonjour`, `Bonjour`},
		{"balises autorisees", `<p>Bonjour <b>Elyon</b></p>`, `<p>Bonjour <b>Elyon</b></p>`},
		{"script", `a<script>alert(1)</script>b`, `ab`},
		{"script casse melangee", `a<ScRiPt type="x">alert(1)</sCrIpT >b`, `ab`},
		{"script non termine", `ok<script>alert(1)`, `ok`},
		{"script imbrique", `a<script>x<script>y</script>z</script>b`, `azb`},
		{"iframe", `a<iframe src="http://x"></iframe>b`, `ab`},
		{"object et embed", `a<object data=x><embed src=y></object>b`, `ab`},
		{"svg", `a<svg onload=alert(1)><circle/></svg>b`, `ab`},
		{"style", `a<style>p{color:red}</style>b`, `ab`},
		{"textarea", `a<textarea><b>x</b></textarea>b`, `ab`},
		{"head et title", `<head><title>T</title></head>body`, `body`},
		{"evenements et style", `<p onclick="x()" style="color:red" class="c" id="i">t</p>`, `<p>t</p>`},
		{"pixel espion", `<img src="http://track.example/p.gif">texte`, `texte`},
		{"image data", `<img src="data:image/png;base64,AAA">x`, `x`},
		{"lien http", `<a href="http://example.com/a?b=1&c=2">x</a>`, `<a href="http://example.com/a?b=1&c=2" rel="noopener noreferrer">x</a>`},
		{"lien https majuscules", `<a href="HTTPS://Example.com">x</a>`, `<a href="HTTPS://Example.com" rel="noopener noreferrer">x</a>`},
		{"lien mailto", `<a href="mailto:a@b.co">m</a>`, `<a href="mailto:a@b.co" rel="noopener noreferrer">m</a>`},
		{"lien sans guillemets", `<a href=https://a.com/x>t</a>`, `<a href="https://a.com/x" rel="noopener noreferrer">t</a>`},
		{"lien avec espaces autour", `<a href=" https://a.com ">x</a>`, `<a href="https://a.com" rel="noopener noreferrer">x</a>`},
		{"lien javascript", `<a href="javascript:alert(1)">x</a>`, `<a>x</a>`},
		{"lien javascript avec tabulation", "<a href=\"java\tscript:alert(1)\">x</a>", `<a>x</a>`},
		{"lien javascript en entite", `<a href="&#106;avascript:alert(1)">x</a>`, `<a>x</a>`},
		{"lien data", `<a href="data:text/html,<script>alert(1)</script>">x</a>`, `<a>x</a>`},
		{"lien avec injection", `<a href='https://a.com/" onmouseover="x'>x</a>`, `<a>x</a>`},
		{"commentaire", `a<!-- <script>alert(1)</script> -->b`, `ab`},
		{"commentaire conditionnel", `a<!--[if gte mso 9]><xml><o:x/></xml><![endif]-->b`, `ab`},
		{"commentaire non termine", `a<!-- b`, `a`},
		{"doctype et instruction", `<!DOCTYPE html><?xml version="1.0"?>x`, `x`},
		{"chevrons isoles", `1 < 2 > 0`, `1 &lt; 2 &gt; 0`},
		{"balise non terminee", `a<b`, `a&lt;b`},
		{"balise non terminee avec attribut", `a<img src="x`, `a&lt;img src="x`},
		{"balises non fermees", `<b><i>x`, `<b><i>x</i></b>`},
		{"fermante orpheline", `x</b>y`, `xy`},
		{"fermante script orpheline", `x</script>y`, `xy`},
		{"mal imbriquee", `<b><i>x</b>y</i>`, `<b><i>x</i></b>y`},
		{"balise inconnue", `<custom>hi</custom>`, `hi`},
		{"font", `<font color="red">hi</font>`, `hi`},
		{"html et body", `<html><body><p>x</p></body></html>`, `<p>x</p>`},
		{"balises vides", `a<br/>b<br>c<hr />d`, `a<br>b<br>c<hr>d`},
		{"tableau", `<table><tr><td colspan="2" onclick="x">a</td><td colspan="2abc" rowspan=3>b</td></tr></table>`, `<table><tr><td colspan="2">a</td><td rowspan="3">b</td></tr></table>`},
		{"chevron dans un attribut", `<p title="a>b">x</p>`, `<p>x</p>`},
		{"fermante avec attribut", `<b>x</b foo="bar">`, `<b>x</b>`},
		{"balise recomposee", `<scr<script></script>ipt>alert(1)</script>`, `ipt&gt;alert(1)`},
		{"chevron puis balise", `<<img>script>alert(1)`, `&lt;script&gt;alert(1)`},
		{"caracteres de controle", "a\x00b\x01c\x7fd\te", "abcd\te"},
		{"utf8 invalide", "a\xffb", "a\uFFFDb"},
		{"accents et unicode", `<p>é à ñ 日本</p>`, `<p>é à ñ 日本</p>`},
		{"entites conservees", `&lt;script&gt;alert(1)&lt;/script&gt;`, `&lt;script&gt;alert(1)&lt;/script&gt;`},
	}
	for _, tc := range cases {
		if got := san(t, tc.in); got != tc.want {
			t.Errorf("%s:\n  entree  %q\n  obtenu  %q\n  attendu %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestSanitizeDepthLimit(t *testing.T) {
	in := strings.Repeat("<div>", 200) + "x" + strings.Repeat("</div>", 200)
	out := san(t, in)
	if strings.Count(out, "<div>") != maxOpenTags || strings.Count(out, "</div>") != maxOpenTags || !strings.Contains(out, "x") {
		t.Fatalf("limite de profondeur incorrecte: %d ouvertes, %d fermees", strings.Count(out, "<div>"), strings.Count(out, "</div>"))
	}
}

func TestSanitizeSizeLimit(t *testing.T) {
	if _, err := SanitizeHTML(make([]byte, MaxHTMLBytes+1)); err != ErrHTMLTooLarge {
		t.Fatalf("HTML trop gros accepte: %v", err)
	}
	if _, err := SanitizeHTML([]byte(strings.Repeat("a", MaxHTMLBytes))); err != nil {
		t.Fatalf("HTML a la limite refuse: %v", err)
	}
}

func TestSanitizeAdversarialInputsAreFast(t *testing.T) {
	inputs := map[string]string{
		"balises ouvertes":      strings.Repeat("<a ", MaxHTMLBytes/3),
		"balises ouvertes et >": strings.Repeat("<a ", MaxHTMLBytes/3-1) + ">",
		"guillemets simples":    strings.Repeat("<a x='", MaxHTMLBytes/6),
		"guillemet ouvert et >": strings.Repeat("<a x=\"", MaxHTMLBytes/6-1) + ">",
		"longues valeurs":       strings.Repeat("<a x=\""+strings.Repeat("b", 3000)+">", MaxHTMLBytes/3010),
		"scripts non fermes":    strings.Repeat("<script>", MaxHTMLBytes/8),
		"commentaires":          strings.Repeat("<!--", MaxHTMLBytes/4),
		"svg imbriques":         strings.Repeat("<svg>", MaxHTMLBytes/5),
		"chevrons":              strings.Repeat("<", MaxHTMLBytes),
		"fermantes orphelines":  strings.Repeat("</b>", MaxHTMLBytes/4),
	}
	for name, in := range inputs {
		start := time.Now()
		if _, err := SanitizeHTML([]byte(in)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("%s: trop lent (%v)", name, d)
		}
	}
}

var (
	outputTag = regexp.MustCompile(`</?(?:p|br|div|span|b|strong|i|em|u|s|strike|sub|sup|ul|ol|li|blockquote|pre|code|h[1-6]|hr|a|table|thead|tbody|tfoot|tr|th|td|caption)(?: href="[A-Za-z0-9._~:/?#\[\]@!$&'()*+,;=%-]*"| rel="noopener noreferrer"| colspan="[0-9]{1,4}"| rowspan="[0-9]{1,4}")*>`)
)

// checkInvariants verifie les garanties de securite sur une sortie.
func checkInvariants(t *testing.T, in, out string) {
	t.Helper()
	rest := outputTag.ReplaceAllString(out, "")
	if strings.ContainsAny(rest, "<>") {
		t.Fatalf("la sortie contient un chevron hors balise autorisee\n entree %q\n sortie %q", in, out)
	}
	for i := 0; i < len(out); i++ {
		c := out[i]
		if c < 0x20 && c != '\t' && c != '\n' && c != '\r' {
			t.Fatalf("caractere de controle dans la sortie %q", out)
		}
	}
	again, err := SanitizeHTML([]byte(out))
	if err != nil || string(again) != out {
		t.Fatalf("assainissement non idempotent\n entree  %q\n sortie  %q\n reprise %q", in, out, again)
	}
}

var randomPool = []string{
	"<", ">", "</", "<p>", "</p>", "<b>", "</b>", `<a href="http://x.y/">`, `<a href='javascript:alert(1)'>`,
	"<a href=", "</a>", "<script>", "</script>", "<script", "<img src=x onerror=alert(1)>", "<!--", "-->", "<!", "<?",
	"<svg>", "</svg>", "<style>", "</style>", "<iframe>", `"`, "'", "=", " ", "\n", "\t", "&lt;", "&#106;", "&",
	"text", "é", "\x00", "<td colspan=2>", "<table>", "</table>", "<br/>", "<div>", "</div>", "<scr", "ipt>",
	"javascript:", "onclick=", "/", "<textarea>", "</textarea>", "<head>", "</head>", "<object>", "</object>",
}

func TestSanitizeRandomInvariants(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 5000; i++ {
		var b strings.Builder
		for k, n := 0, 1+rng.Intn(40); k < n; k++ {
			b.WriteString(randomPool[rng.Intn(len(randomPool))])
		}
		in := b.String()
		checkInvariants(t, in, san(t, in))
	}
}

func FuzzSanitizeHTML(f *testing.F) {
	for _, s := range []string{`<p>x</p>`, `<script>alert(1)</script>`, `<a href="javascript:x">y</a>`, `<!--a-->`, `<<b>`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out, err := SanitizeHTML([]byte(in))
		if err != nil {
			return
		}
		checkInvariants(t, in, string(out))
	})
}
