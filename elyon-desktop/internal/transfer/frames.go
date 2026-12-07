// Package transfer envoie et recoit des fichiers sur une connexion Elyon deja
// chiffree (module net). Le format des trames est decrit dans
// docs/modules/transfer.md et verifie par docs/testvectors/transfer-vectors.json.
//
// Deroulement : l'envoyeur propose le fichier (FILE_OFFER), le destinataire
// l'accepte (FILE_ACCEPT) ou le refuse (FILE_CANCEL), puis l'envoyeur envoie
// les blocs dans l'ordre (FILE_BLOCK) et termine par l'empreinte SHA-256 du
// fichier (FILE_END). Chaque cote peut annuler a tout moment (FILE_CANCEL).
package transfer

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"unicode/utf8"
)

const (
	// IDSize est la taille de l'identifiant d'un transfert.
	IDSize = 16
	// MaxNameBytes borne le nom du fichier (UTF-8).
	MaxNameBytes = 255
	// MaxFileSize borne la taille d'un fichier (16 Gio).
	MaxFileSize = 16 << 30
	// BlockSize est la taille des blocs envoyes par le PC.
	BlockSize = 256 << 10
	// MaxBlockSize borne la taille d'un bloc recu.
	MaxBlockSize = 1 << 20
)

// Reason explique un FILE_CANCEL.
type Reason byte

const (
	ReasonRefused   Reason = 0x01 // refuse par l'utilisateur
	ReasonCancelled Reason = 0x02 // annule par l'utilisateur
	ReasonBusy      Reason = 0x03 // trop de transferts en cours
	ReasonTooLarge  Reason = 0x04 // fichier trop grand
	ReasonIO        Reason = 0x05 // erreur de lecture ou d'ecriture
	ReasonCorrupt   Reason = 0x06 // bloc hors ordre, taille ou empreinte fausse
	ReasonTimeout   Reason = 0x07 // pas de reponse ou transfert bloque
)

// String decrit la raison en francais (pour les messages a l'utilisateur).
func (r Reason) String() string {
	switch r {
	case ReasonRefused:
		return "refuse par le destinataire"
	case ReasonCancelled:
		return "annule"
	case ReasonBusy:
		return "trop de transferts en cours"
	case ReasonTooLarge:
		return "fichier trop grand"
	case ReasonIO:
		return "erreur de lecture ou d'ecriture"
	case ReasonCorrupt:
		return "fichier altere pendant le transfert"
	case ReasonTimeout:
		return "delai depasse"
	}
	return "raison inconnue"
}

// ErrBadFrame signale un contenu de trame de fichier invalide.
var ErrBadFrame = errors.New("transfer: trame de fichier invalide")

// ID identifie un transfert.
type ID [IDSize]byte

// Offer est le contenu d'un FILE_OFFER :
// id (16) || taille (u64 BE) || longueur du nom (u16 BE) || nom UTF-8.
type Offer struct {
	ID   ID
	Size int64
	Name string
}

// EncodeOffer fabrique le contenu d'un FILE_OFFER.
func EncodeOffer(o Offer) ([]byte, error) {
	if o.Size < 0 || o.Size > MaxFileSize || len(o.Name) == 0 || len(o.Name) > MaxNameBytes || !utf8.ValidString(o.Name) {
		return nil, ErrBadFrame
	}
	p := make([]byte, 0, IDSize+10+len(o.Name))
	p = append(p, o.ID[:]...)
	p = binary.BigEndian.AppendUint64(p, uint64(o.Size))
	p = binary.BigEndian.AppendUint16(p, uint16(len(o.Name)))
	return append(p, o.Name...), nil
}

// ParseOffer lit un FILE_OFFER.
func ParseOffer(p []byte) (Offer, error) {
	var o Offer
	if len(p) < IDSize+10 {
		return o, ErrBadFrame
	}
	copy(o.ID[:], p)
	size := binary.BigEndian.Uint64(p[IDSize:])
	n := int(binary.BigEndian.Uint16(p[IDSize+8:]))
	name := p[IDSize+10:]
	if size > MaxFileSize || n == 0 || n > MaxNameBytes || len(name) != n || !utf8.Valid(name) {
		return o, ErrBadFrame
	}
	o.Size, o.Name = int64(size), string(name)
	return o, nil
}

// EncodeID fabrique le contenu d'un FILE_ACCEPT (l'identifiant seul).
func EncodeID(id ID) []byte { return append([]byte(nil), id[:]...) }

// ParseID lit un FILE_ACCEPT.
func ParseID(p []byte) (ID, error) {
	var id ID
	if len(p) != IDSize {
		return id, ErrBadFrame
	}
	copy(id[:], p)
	return id, nil
}

// EncodeBlock fabrique un FILE_BLOCK : id (16) || position (u64 BE) || donnees.
func EncodeBlock(id ID, offset int64, data []byte) ([]byte, error) {
	if offset < 0 || len(data) == 0 || len(data) > MaxBlockSize {
		return nil, ErrBadFrame
	}
	p := make([]byte, 0, IDSize+8+len(data))
	p = append(p, id[:]...)
	p = binary.BigEndian.AppendUint64(p, uint64(offset))
	return append(p, data...), nil
}

// ParseBlock lit un FILE_BLOCK. data pointe dans p.
func ParseBlock(p []byte) (id ID, offset int64, data []byte, err error) {
	if len(p) <= IDSize+8 || len(p) > IDSize+8+MaxBlockSize {
		return id, 0, nil, ErrBadFrame
	}
	copy(id[:], p)
	off := binary.BigEndian.Uint64(p[IDSize:])
	if off > MaxFileSize {
		return id, 0, nil, ErrBadFrame
	}
	return id, int64(off), p[IDSize+8:], nil
}

// EncodeEnd fabrique un FILE_END : id (16) || SHA-256 du fichier (32).
func EncodeEnd(id ID, sum [sha256.Size]byte) []byte {
	return append(append([]byte(nil), id[:]...), sum[:]...)
}

// ParseEnd lit un FILE_END.
func ParseEnd(p []byte) (id ID, sum [sha256.Size]byte, err error) {
	if len(p) != IDSize+sha256.Size {
		return id, sum, ErrBadFrame
	}
	copy(id[:], p)
	copy(sum[:], p[IDSize:])
	return id, sum, nil
}

// EncodeCancel fabrique un FILE_CANCEL : id (16) || raison (1).
func EncodeCancel(id ID, r Reason) []byte {
	return append(append([]byte(nil), id[:]...), byte(r))
}

// ParseCancel lit un FILE_CANCEL. Une raison inconnue est acceptee telle quelle.
func ParseCancel(p []byte) (ID, Reason, error) {
	var id ID
	if len(p) != IDSize+1 {
		return id, 0, ErrBadFrame
	}
	copy(id[:], p)
	return id, Reason(p[IDSize]), nil
}
