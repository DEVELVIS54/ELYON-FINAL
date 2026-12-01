package clipboard

import (
	"bytes"
	"unicode/utf16"
	"unicode/utf8"
)

// NormalizeText prepare un texte pour le presse-papiers : coupe au premier
// octet nul (fin de chaine Windows) et remplace les sequences UTF-8 invalides
// par U+FFFD. Le meme traitement est applique a la lecture et a l'ecriture,
// ce qui garantit que l'empreinte anti-echo est identique des deux cotes.
func NormalizeText(b []byte) []byte {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	if utf8.Valid(b) {
		return b
	}
	return bytes.ToValidUTF8(b, []byte("\uFFFD"))
}

// utf16ToUTF8 convertit du UTF-16 en UTF-8, en s'arretant au premier zero.
// Les demi-paires invalides deviennent U+FFFD.
func utf16ToUTF8(u []uint16) []byte {
	n := 0
	for n < len(u) && u[n] != 0 {
		n++
	}
	return []byte(string(utf16.Decode(u[:n])))
}

// utf8ToUTF16Z convertit un texte UTF-8 normalise en UTF-16 termine par un zero.
func utf8ToUTF16Z(b []byte) []uint16 {
	return append(utf16.Encode([]rune(string(b))), 0)
}
