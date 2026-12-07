package net

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"strings"

	"elyon/internal/crypto"
)

// Poignee de main (en clair, avant toute trame chiffree).
//
//	offset  taille  champ
//	0       2       magic 0x45 0x48 ("EH")
//	2       1       version (1)
//	3       1       code : mode (telephone -> PC) ou statut (PC -> telephone)
//	4       16      UUID de l'emetteur (binaire)
//	20      16      demi-sel aleatoire de l'emetteur
//
// Sel de session = demi-sel du telephone || demi-sel du PC (32 octets), puis
// crypto.DeriveSessionKeys(K_master, sel). Chaque appareil apporte sa moitie :
// aucun des deux ne peut imposer seul la reutilisation d'un sel.
const (
	HelloSize     = 36
	HalfSaltSize  = 16
	SessionSalt   = 2 * HalfSaltSize
	helloMagic0   = 0x45
	helloMagic1   = 0x48
	HelloVersion  = 1
	uuidByteSize  = 16
	pairAckSize   = 16 + uuidByteSize // jeton || UUID du telephone
	pairReplySize = 1
)

// Mode est le code d'un HELLO envoye par le telephone.
type Mode byte

const (
	ModePair   Mode = 0x01 // premier appairage (QR code)
	ModeResume Mode = 0x02 // reconnexion d'un telephone deja appaire
)

// Status est le code d'un HELLO envoye par le PC.
type Status byte

const (
	StatusOK          Status = 0x00
	StatusNoPairing   Status = 0x01 // aucun QR code en cours
	StatusUnknownPeer Status = 0x02 // telephone non appaire
	StatusBusy        Status = 0x03 // trop de connexions en cours
)

// Statut renvoye par le PC dans son PAIR_ACK (1 octet).
const (
	PairOK       byte = 0x00
	PairBadToken byte = 0x01
	PairRefused  byte = 0x02 // QR code expire, annule, verrouille ou erreur du coffre
)

// Hello est un message de poignee de main decode.
type Hello struct {
	Code byte
	UUID string // forme 8-4-4-4-12 en minuscules
	Salt [HalfSaltSize]byte
}

// Encode produit les 36 octets du message.
func (h Hello) Encode() ([HelloSize]byte, error) {
	var b [HelloSize]byte
	id, err := uuidToBytes(h.UUID)
	if err != nil {
		return b, err
	}
	b[0], b[1], b[2], b[3] = helloMagic0, helloMagic1, HelloVersion, h.Code
	copy(b[4:20], id[:])
	copy(b[20:36], h.Salt[:])
	return b, nil
}

// ParseHello decode et valide un message de 36 octets.
func ParseHello(b []byte) (Hello, error) {
	var h Hello
	if len(b) != HelloSize || b[0] != helloMagic0 || b[1] != helloMagic1 || b[2] != HelloVersion {
		return h, ErrBadHello
	}
	h.Code = b[3]
	h.UUID = uuidFromBytes(b[4:20])
	copy(h.Salt[:], b[20:36])
	return h, nil
}

func readHello(r io.Reader) (Hello, error) {
	var b [HelloSize]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return Hello{}, err
	}
	return ParseHello(b[:])
}

func writeHello(w io.Writer, h Hello) error {
	b, err := h.Encode()
	if err != nil {
		return err
	}
	_, err = w.Write(b[:])
	return err
}

func newHalfSalt() ([HalfSaltSize]byte, error) {
	var s [HalfSaltSize]byte
	_, err := rand.Read(s[:])
	return s, err
}

// SessionSaltOf concatene les deux demi-sels (telephone puis PC).
func SessionSaltOf(phone, pc [HalfSaltSize]byte) []byte {
	s := make([]byte, 0, SessionSalt)
	s = append(s, phone[:]...)
	return append(s, pc[:]...)
}

// EncodePairAck construit le PAIR_ACK du telephone : jeton (16 o) || UUID (16 o).
func EncodePairAck(token []byte, phoneUUID string) ([]byte, error) {
	if len(token) != 16 {
		return nil, fmt.Errorf("%w: jeton de 16 octets attendu", ErrInvalidConfig)
	}
	id, err := uuidToBytes(phoneUUID)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, pairAckSize)
	out = append(out, token...)
	return append(out, id[:]...), nil
}

// ParsePairAck decode le PAIR_ACK du telephone.
func ParsePairAck(p []byte) (token []byte, phoneUUID string, err error) {
	if len(p) != pairAckSize {
		return nil, "", ErrUnexpectedFrame
	}
	return p[:16], uuidFromBytes(p[16:]), nil
}

// NormalizeUUID valide un UUID 8-4-4-4-12 et le renvoie en minuscules.
func NormalizeUUID(s string) (string, error) {
	b, err := uuidToBytes(s)
	if err != nil {
		return "", err
	}
	return uuidFromBytes(b[:]), nil
}

func uuidToBytes(s string) ([uuidByteSize]byte, error) {
	var out [uuidByteSize]byte
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return out, fmt.Errorf("%w: UUID invalide", ErrInvalidConfig)
	}
	h := s[0:8] + s[9:13] + s[14:18] + s[19:23] + s[24:36]
	if _, err := hex.Decode(out[:], []byte(h)); err != nil {
		return out, fmt.Errorf("%w: UUID invalide", ErrInvalidConfig)
	}
	return out, nil
}

func uuidFromBytes(b []byte) string {
	h := hex.EncodeToString(b)
	return strings.Join([]string{h[0:8], h[8:12], h[12:16], h[16:20], h[20:32]}, "-")
}

// zeroKeys efface les cles de session une fois les chiffreurs crees : AES
// developpe la cle a sa creation et ne garde pas le tampon d'origine.
func zeroKeys(k *crypto.SessionKeys) {
	if k != nil {
		k.Zeroize()
	}
}
