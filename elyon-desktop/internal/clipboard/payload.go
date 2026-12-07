package clipboard

import (
	"encoding/binary"
	"errors"
	"unicode/utf8"
)

// Contenu des trames du presse-papiers (specification partagee avec Android) :
//
//    CLIP_TEXT (0x10)      : texte UTF-8
//    CLIP_RICH_TEXT (0x11) : longueur du texte (4 octets, big-endian) || texte UTF-8 || HTML assaini
//
// Le texte d'un CLIP_RICH_TEXT peut etre vide (HTML seul) ; son HTML ne l'est
// jamais. Le recepteur assainit toujours le HTML recu avant de l'utiliser.

// ErrBadPayload signale un contenu de trame du presse-papiers invalide.
var ErrBadPayload = errors.New("clipboard: contenu de trame invalide")

// EncodePayload prepare le contenu d'une trame. rich vaut true pour une trame
// CLIP_RICH_TEXT (HTML present), false pour CLIP_TEXT.
func EncodePayload(text, html []byte) (payload []byte, rich bool, err error) {
	if len(text) > MaxTextBytes || len(html) > MaxHTMLBytes || !utf8.Valid(text) {
		return nil, false, ErrBadPayload
	}
	if len(html) == 0 {
		if len(text) == 0 {
			return nil, false, ErrBadPayload
		}
		return append([]byte(nil), text...), false, nil
	}
	p := make([]byte, 4, 4+len(text)+len(html))
	binary.BigEndian.PutUint32(p, uint32(len(text)))
	p = append(p, text...)
	return append(p, html...), true, nil
}

// DecodePayload lit le contenu d'une trame CLIP_TEXT (rich = false) ou
// CLIP_RICH_TEXT (rich = true). Les tranches renvoyees pointent dans p.
func DecodePayload(rich bool, p []byte) (text, html []byte, err error) {
	if !rich {
		if len(p) == 0 || len(p) > MaxTextBytes || !utf8.Valid(p) {
			return nil, nil, ErrBadPayload
		}
		return p, nil, nil
	}
	if len(p) < 4 {
		return nil, nil, ErrBadPayload
	}
	n := binary.BigEndian.Uint32(p)
	if n > MaxTextBytes || uint64(n) > uint64(len(p)-4) {
		return nil, nil, ErrBadPayload
	}
	text, html = p[4:4+n], p[4+n:]
	if len(html) == 0 || len(html) > MaxHTMLBytes || !utf8.Valid(text) {
		return nil, nil, ErrBadPayload
	}
	return text, html, nil
}
