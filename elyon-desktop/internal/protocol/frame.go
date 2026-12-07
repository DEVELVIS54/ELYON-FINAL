// Package protocol definit le format binaire des trames Elyon et la
// protection anti-rejeu. Il s'appuie uniquement sur internal/crypto.
//
// Format d'une trame (tous les entiers en big-endian) :
//
//	offset  taille  champ
//	0       2       magic 0x45 0x4C ("EL")
//	2       1       version (1)
//	3       1       type de trame
//	4       8       seq (compteur monotone, egal au compteur du nonce)
//	12      8       timestamp_ms (horloge de l'emetteur)
//	20      4       length (taille du texte chiffre, tag de 16 octets inclus)
//	24      12      nonce (4 octets de session + compteur 64 bits)
//	36      length  texte chiffre || tag GCM
//
// Les 24 premiers octets forment l'en-tete, authentifie en AAD.
package protocol

import (
	"encoding/binary"
	"errors"
	"io"

	"elyon/internal/crypto"
)

const (
	Magic0  byte = 0x45 // 'E'
	Magic1  byte = 0x4C // 'L'
	Version byte = 1

	// HeaderSize : magic(2) + version(1) + type(1) + seq(8) + timestamp(8) + length(4).
	HeaderSize = 24
	// FrameOverhead : octets ajoutes autour d'un message en clair.
	FrameOverhead = HeaderSize + crypto.NonceSize + crypto.TagSize

	// MaxPayload borne la taille d'un message en clair (2 Mio).
	MaxPayload = 2 << 20
	// MaxCiphertext borne la taille declaree dans l'en-tete.
	MaxCiphertext = MaxPayload + crypto.TagSize
)

// FrameType identifie la nature d'une trame.
type FrameType uint8

const (
	TypePairAck      FrameType = 0x01 // accuse d'appairage
	TypeClipText     FrameType = 0x10 // texte brut
	TypeClipRichText FrameType = 0x11 // texte enrichi (HTML assaini)
	TypeFileOffer    FrameType = 0x20 // proposition de fichier
	TypeFileBlock    FrameType = 0x21 // bloc de fichier
	TypeFileEnd      FrameType = 0x22 // fin de fichier
	TypeFileAccept   FrameType = 0x23 // fichier accepte par le destinataire
	TypeFileCancel   FrameType = 0x24 // fichier refuse ou transfert annule
	TypePing         FrameType = 0x30 // keepalive
	TypeClose        FrameType = 0x3F // fermeture propre
)

// Valid indique si le type est connu.
func (t FrameType) Valid() bool {
	switch t {
	case TypePairAck, TypeClipText, TypeClipRichText,
		TypeFileOffer, TypeFileBlock, TypeFileEnd, TypeFileAccept, TypeFileCancel,
		TypePing, TypeClose:
		return true
	}
	return false
}

var (
	ErrFrameTooShort   = errors.New("protocol: trame trop courte")
	ErrBadMagic        = errors.New("protocol: magic invalide")
	ErrBadVersion      = errors.New("protocol: version non supportee")
	ErrUnknownType     = errors.New("protocol: type de trame inconnu")
	ErrBadLength       = errors.New("protocol: longueur incoherente")
	ErrFrameTooLarge   = errors.New("protocol: trame trop grande")
	ErrSeqMismatch     = errors.New("protocol: seq different du compteur du nonce")
	ErrReplay          = errors.New("protocol: trame rejouee ou hors ordre")
	ErrStale           = errors.New("protocol: horodatage hors de la fenetre autorisee")
	ErrSessionMismatch = errors.New("protocol: prefixe de session different")
)

// Header est l'en-tete decode d'une trame.
type Header struct {
	Type        FrameType
	Seq         uint64
	TimestampMs int64
	Length      uint32 // taille du texte chiffre, tag inclus
}

// ParseHeader decode et valide les 24 premiers octets d'une trame.
func ParseHeader(b []byte) (Header, error) {
	var h Header
	if len(b) < HeaderSize {
		return h, ErrFrameTooShort
	}
	if b[0] != Magic0 || b[1] != Magic1 {
		return h, ErrBadMagic
	}
	if b[2] != Version {
		return h, ErrBadVersion
	}
	h.Type = FrameType(b[3])
	if !h.Type.Valid() {
		return h, ErrUnknownType
	}
	h.Seq = binary.BigEndian.Uint64(b[4:12])
	h.TimestampMs = int64(binary.BigEndian.Uint64(b[12:20]))
	h.Length = binary.BigEndian.Uint32(b[20:24])
	if h.Length < crypto.TagSize {
		return h, ErrBadLength
	}
	if h.Length > MaxCiphertext {
		return h, ErrFrameTooLarge
	}
	return h, nil
}

// ReadFrame lit exactement une trame sur un flux (TCP). La taille declaree
// est verifiee avant toute allocation, ce qui borne la memoire utilisee.
func ReadFrame(r io.Reader) ([]byte, error) {
	var hb [HeaderSize]byte
	if _, err := io.ReadFull(r, hb[:]); err != nil {
		return nil, err
	}
	h, err := ParseHeader(hb[:])
	if err != nil {
		return nil, err
	}
	frame := make([]byte, HeaderSize+crypto.NonceSize+int(h.Length))
	copy(frame, hb[:])
	if _, err := io.ReadFull(r, frame[HeaderSize:]); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return frame, nil
}
