// Package pairing gere l'appairage du PC avec un telephone (cote PC) : creation
// de la cle K_master et du jeton a usage unique, URI du QR code, et session
// d'appairage limitee dans le temps (60 secondes), a usage unique et limitee en
// nombre d'essais. Les secrets sont effaces de la memoire des que la session
// se ferme.
package pairing

import (
	"crypto/rand"
	"errors"
	"fmt"
	"time"
)

const (
	// TokenSize est la taille du jeton a usage unique (128 bits).
	TokenSize = 16
	// DefaultTTL est la duree de validite du QR code.
	DefaultTTL = 60 * time.Second
	// MaxAttempts est le nombre d'essais de jeton errone avant verrouillage.
	MaxAttempts = 3

	URIScheme  = "elyon"
	URIHost    = "pair"
	URIVersion = 1
)

var (
	ErrInvalidURI      = errors.New("pairing: URI d'appairage invalide")
	ErrInvalidConfig   = errors.New("pairing: configuration de session invalide")
	ErrExpired         = errors.New("pairing: QR code expire")
	ErrSessionClosed   = errors.New("pairing: session d'appairage fermee")
	ErrBadToken        = errors.New("pairing: jeton incorrect")
	ErrTooManyAttempts = errors.New("pairing: trop d'essais, session verrouillee")
	ErrInvalidPeerID   = errors.New("pairing: identifiant de telephone invalide (UUID attendu)")
)

// NewUUID genere un identifiant d'appareil (UUID version 4).
func NewUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
