package clipboard

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
)

var ErrBadCFHTML = errors.New("clipboard: format CF_HTML invalide")

const (
	startMarker = "<!--StartFragment-->"
	endMarker   = "<!--EndFragment-->"
	cfHeaderFmt = "Version:0.9\r\nStartHTML:%010d\r\nEndHTML:%010d\r\nStartFragment:%010d\r\nEndFragment:%010d\r\n"
	cfPrefix    = "<html><body>\r\n" + startMarker
	cfSuffix    = endMarker + "\r\n</body></html>"
)

// ExtractCFHTMLFragment extrait le fragment HTML d'un contenu CF_HTML (UTF-8).
// Il utilise les decalages de l'en-tete et, s'ils sont invalides, les
// marqueurs StartFragment et EndFragment.
func ExtractCFHTMLFragment(b []byte) ([]byte, error) {
	head := b
	if len(head) > 1024 {
		head = head[:1024]
	}
	start, ok1 := headerOffset(head, "StartFragment:")
	end, ok2 := headerOffset(head, "EndFragment:")
	if ok1 && ok2 && start <= end && end <= len(b) {
		return b[start:end], nil
	}
	s := bytes.Index(b, []byte(startMarker))
	if s < 0 {
		return nil, ErrBadCFHTML
	}
	s += len(startMarker)
	e := bytes.Index(b[s:], []byte(endMarker))
	if e < 0 {
		return nil, ErrBadCFHTML
	}
	return b[s : s+e], nil
}

func headerOffset(head []byte, key string) (int, bool) {
	i := bytes.Index(head, []byte(key))
	if i < 0 {
		return 0, false
	}
	i += len(key)
	j := i
	for j < len(head) && head[j] >= '0' && head[j] <= '9' {
		j++
	}
	if j == i || j-i > 10 {
		return 0, false
	}
	v, err := strconv.Atoi(string(head[i:j]))
	if err != nil {
		return 0, false
	}
	return v, true
}

// BuildCFHTML enveloppe un fragment HTML (UTF-8) dans le format CF_HTML, avec
// les decalages d'octets corrects, pour l'ecrire dans le presse-papiers Windows.
func BuildCFHTML(fragment []byte) []byte {
	headerLen := len(fmt.Sprintf(cfHeaderFmt, 0, 0, 0, 0))
	startHTML := headerLen
	startFrag := headerLen + len(cfPrefix)
	endFrag := startFrag + len(fragment)
	endHTML := endFrag + len(cfSuffix)
	out := make([]byte, 0, endHTML)
	out = append(out, fmt.Sprintf(cfHeaderFmt, startHTML, endHTML, startFrag, endFrag)...)
	out = append(out, cfPrefix...)
	out = append(out, fragment...)
	out = append(out, cfSuffix...)
	return out
}
