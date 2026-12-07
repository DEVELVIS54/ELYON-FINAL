package ui

import (
	"strings"
	"time"
	"unicode/utf8"
)

// QRModules est ce qu'il faut d'un QR code pour l'envoyer a la fenetre
// (*pairing.QR convient).
type QRModules interface {
	Black(x, y int) bool
}

// PairingFromQR prepare la description d'une session d'appairage.
func PairingFromQR(q QRModules, size int, expires time.Time) Pairing {
	var b strings.Builder
	b.Grow(size * size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if q.Black(x, y) {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		}
	}
	return Pairing{Active: true, Size: size, Modules: b.String(), ExpiresAtMs: expires.UnixMilli()}
}

// Preview renvoie le debut d'un texte UTF-8 (max caracteres au plus), sans
// caracteres de controle autres que le saut de ligne et la tabulation.
func Preview(text []byte, max int) (string, bool) {
	var b strings.Builder
	n := 0
	for len(text) > 0 {
		if n >= max {
			return b.String(), true
		}
		r, size := utf8.DecodeRune(text)
		text = text[size:]
		switch {
		case r == utf8.RuneError && size <= 1:
			r = '�'
		case r == '\r':
			continue
		case r < 0x20 && r != '\n' && r != '\t', r == 0x7f:
			r = ' '
		}
		b.WriteRune(r)
		n++
	}
	return b.String(), false
}
