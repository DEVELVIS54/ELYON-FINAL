package clipboard

import (
	"errors"
	"strings"
)

const (
	// MaxHTMLBytes borne la taille du HTML accepte (1 Mio).
	MaxHTMLBytes = 1 << 20

	maxOpenTags = 64   // profondeur maximale d'imbrication conservee
	maxTagLen   = 4096 // longueur maximale d'une balise analysee
	maxAttrs    = 32   // nombre maximal d'attributs lus par balise
	maxHrefLen  = 2048
)

// ErrHTMLTooLarge est renvoyee quand le HTML depasse MaxHTMLBytes.
var ErrHTMLTooLarge = errors.New("clipboard: HTML trop volumineux")

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// Balises conservees (liste blanche). Tout le reste est retire.
var allowedTags = setOf(
	"p", "br", "div", "span", "b", "strong", "i", "em", "u", "s", "strike",
	"sub", "sup", "ul", "ol", "li", "blockquote", "pre", "code",
	"h1", "h2", "h3", "h4", "h5", "h6", "hr", "a",
	"table", "thead", "tbody", "tfoot", "tr", "th", "td", "caption",
)

var voidTags = setOf("br", "hr")

// Balises retirees AVEC leur contenu (code actif, ressources, formulaires...).
var dropWithContent = setOf(
	"script", "style", "iframe", "frame", "frameset", "object", "embed",
	"applet", "noscript", "template", "svg", "math", "title", "head",
	"textarea", "select", "xmp", "noembed", "noframes", "audio", "video", "canvas",
)

// Balises dont le contenu est du texte brut : la premiere balise fermante
// correspondante termine l'element, sans imbrication.
var rawTextTags = setOf("script", "style", "textarea", "title", "xmp", "noembed", "noframes", "iframe")

// SanitizeHTML assainit un fragment HTML. La sortie est reconstruite a partir
// d'une liste blanche : seules les balises autorisees sont emises, sans
// attributs de style, de classe ni d'evenement ; les images (dont les pixels
// espions) sont retirees ; les liens sont limites a http, https et mailto ;
// les commentaires et le code actif disparaissent ; tout texte est echappe.
func SanitizeHTML(in []byte) ([]byte, error) {
	if len(in) > MaxHTMLBytes {
		return nil, ErrHTMLTooLarge
	}
	s := strings.ToValidUTF8(string(in), "\uFFFD")
	return []byte(sanitize(s)), nil
}

func sanitize(s string) string {
	lower := asciiLower(s)
	n := len(s)
	var out strings.Builder
	out.Grow(n)
	var stack []string

	i := 0
	for i < n {
		if s[i] != '<' {
			end := n
			if k := strings.IndexByte(s[i:], '<'); k >= 0 {
				end = i + k
			}
			writeText(&out, s[i:end])
			i = end
			continue
		}
		switch {
		case strings.HasPrefix(s[i:], "<!--"):
			if k := strings.Index(s[i+4:], "-->"); k < 0 {
				i = n
			} else {
				i += 4 + k + 3
			}

		case i+1 < n && (s[i+1] == '!' || s[i+1] == '?'):
			if k := strings.IndexByte(s[i:], '>'); k < 0 {
				i = n
			} else {
				i += k + 1
			}

		case i+2 < n && s[i+1] == '/' && isAlpha(s[i+2]):
			name, _, _, next, ok := parseTag(s, lower, i+2)
			if !ok {
				out.WriteString("&lt;")
				i++
				break
			}
			i = next
			if allowedTags[name] && !voidTags[name] {
				for k := len(stack) - 1; k >= 0; k-- {
					if stack[k] == name {
						for len(stack) > k {
							out.WriteString("</" + stack[len(stack)-1] + ">")
							stack = stack[:len(stack)-1]
						}
						break
					}
				}
			}

		case i+1 < n && isAlpha(s[i+1]):
			name, attrs, _, next, ok := parseTag(s, lower, i+1)
			if !ok {
				out.WriteString("&lt;")
				i++
				break
			}
			i = next
			switch {
			case dropWithContent[name]:
				i = skipElement(lower, name, i)
			case allowedTags[name] && (voidTags[name] || len(stack) < maxOpenTags):
				writeStartTag(&out, name, attrs)
				if !voidTags[name] {
					stack = append(stack, name)
				}
			}

		default:
			out.WriteString("&lt;")
			i++
		}
	}
	for len(stack) > 0 {
		out.WriteString("</" + stack[len(stack)-1] + ">")
		stack = stack[:len(stack)-1]
	}
	return out.String()
}

// parseTag analyse une balise dont le nom commence a l'indice start. Elle
// renvoie ok=false si la balise n'est pas terminee ou depasse maxTagLen.
func parseTag(s, lower string, start int) (name string, attrs [][2]string, selfClosing bool, next int, ok bool) {
	n := len(s)
	limit := start + maxTagLen
	if limit > n {
		limit = n
	}
	// Sans '>' dans la fenetre autorisee, la balise ne peut pas etre valide :
	// on abandonne tout de suite (evite un cout quadratique sur du HTML hostile).
	if strings.IndexByte(s[start:limit], '>') < 0 {
		return "", nil, false, 0, false
	}
	j := start
	for j < limit && !isSpace(s[j]) && s[j] != '/' && s[j] != '>' {
		j++
	}
	name = lower[start:j]
	for {
		slash := false
		for j < limit && (isSpace(s[j]) || s[j] == '/') {
			slash = s[j] == '/'
			j++
		}
		if j >= limit {
			return "", nil, false, 0, false
		}
		if s[j] == '>' {
			return name, attrs, slash, j + 1, true
		}
		as := j
		j++
		for j < limit && !isSpace(s[j]) && s[j] != '=' && s[j] != '/' && s[j] != '>' {
			j++
		}
		an := lower[as:j]
		for j < limit && isSpace(s[j]) {
			j++
		}
		val := ""
		if j < limit && s[j] == '=' {
			j++
			for j < limit && isSpace(s[j]) {
				j++
			}
			if j >= limit {
				return "", nil, false, 0, false
			}
			if s[j] == '"' || s[j] == '\'' {
				q := s[j]
				k := strings.IndexByte(s[j+1:limit], q)
				if k < 0 {
					return "", nil, false, 0, false
				}
				val = s[j+1 : j+1+k]
				j += 1 + k + 1
			} else {
				vs := j
				for j < limit && !isSpace(s[j]) && s[j] != '>' {
					j++
				}
				val = s[vs:j]
			}
		}
		if len(attrs) < maxAttrs {
			attrs = append(attrs, [2]string{an, val})
		}
	}
}

// skipElement renvoie l'indice qui suit la balise fermante de l'element dont
// le contenu commence en from, ou len(lower) si elle est introuvable (tout le
// reste est alors supprime).
func skipElement(lower, name string, from int) int {
	raw := rawTextTags[name]
	closeP := "</" + name
	openP := "<" + name
	n := len(lower)
	depth := 1
	i := from
	for i < n {
		k := strings.IndexByte(lower[i:], '<')
		if k < 0 {
			return n
		}
		i += k
		if strings.HasPrefix(lower[i:], closeP) && isDelim(lower, i+len(closeP)) {
			g := strings.IndexByte(lower[i:], '>')
			if g < 0 {
				return n
			}
			i += g + 1
			depth--
			if depth == 0 || raw {
				return i
			}
			continue
		}
		if !raw && strings.HasPrefix(lower[i:], openP) && isDelim(lower, i+len(openP)) {
			depth++
		}
		i++
	}
	return n
}

func writeStartTag(out *strings.Builder, name string, attrs [][2]string) {
	out.WriteByte('<')
	out.WriteString(name)
	switch name {
	case "a":
		for _, a := range attrs {
			if a[0] == "href" {
				if h, ok := safeHref(a[1]); ok {
					out.WriteString(` href="` + h + `" rel="noopener noreferrer"`)
				}
				break
			}
		}
	case "td", "th":
		seenCol, seenRow := false, false
		for _, a := range attrs {
			switch {
			case a[0] == "colspan" && !seenCol && isSmallNumber(a[1]):
				out.WriteString(` colspan="` + a[1] + `"`)
				seenCol = true
			case a[0] == "rowspan" && !seenRow && isSmallNumber(a[1]):
				out.WriteString(` rowspan="` + a[1] + `"`)
				seenRow = true
			}
		}
	}
	out.WriteByte('>')
}

// safeHref n'accepte que http, https et mailto, avec uniquement des
// caracteres d'URL ASCII (pas d'espace, de guillemet ni de chevron).
func safeHref(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > maxHrefLen {
		return "", false
	}
	lv := asciiLower(v)
	if !strings.HasPrefix(lv, "http://") && !strings.HasPrefix(lv, "https://") && !strings.HasPrefix(lv, "mailto:") {
		return "", false
	}
	for i := 0; i < len(v); i++ {
		if !isHrefChar(v[i]) {
			return "", false
		}
	}
	return v, true
}

func writeText(out *strings.Builder, t string) {
	for i := 0; i < len(t); i++ {
		c := t[i]
		switch {
		case c == '>':
			out.WriteString("&gt;")
		case c < 0x20 && c != '\t' && c != '\n' && c != '\r':
			// caractere de controle : supprime
		case c == 0x7f:
		default:
			out.WriteByte(c)
		}
	}
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func isAlpha(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

func isDelim(s string, i int) bool {
	return i >= len(s) || isSpace(s[i]) || s[i] == '/' || s[i] == '>'
}

func isSmallNumber(v string) bool {
	if v == "" || len(v) > 4 {
		return false
	}
	for i := 0; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	return true
}

func isHrefChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("-._~:/?#[]@!$&'()*+,;=%", c) >= 0
}
