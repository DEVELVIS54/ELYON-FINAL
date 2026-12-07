// Package net gere les connexions TCP persistantes d'Elyon entre le PC et le
// telephone : poignee de main en clair (HELLO, 36 octets dans chaque sens),
// derivation des cles de session (HKDF, sel de 32 octets fourni pour moitie
// par chaque appareil), appairage par PAIR_ACK, keepalive PING, fermeture par
// CLOSE, reconnexion (derniere adresse puis mDNS) et annonce mDNS
// _elyon._tcp.local. Le format des trames chiffrees est celui du module
// protocol ; la poignee de main est decrite dans docs/modules/net.md.
//
// Le PC est le serveur (Server) ; le telephone est le client (Dial,
// Reconnector). Le client Go sert de reference pour Android et pour les tests.
package net

import (
	"errors"
	"time"
)

const (
	// DefaultHandshakeTimeout borne la duree de la poignee de main.
	DefaultHandshakeTimeout = 10 * time.Second
	// DefaultPingInterval : un PING part si rien n'a ete envoye depuis ce delai.
	DefaultPingInterval = 15 * time.Second
	// DefaultIdleTimeout : la connexion est coupee si rien n'est recu pendant ce delai.
	DefaultIdleTimeout = 45 * time.Second
	// DefaultWriteTimeout borne l'ecriture d'une trame.
	DefaultWriteTimeout = 10 * time.Second
	// DefaultMaxHandshakes borne le nombre de poignees de main simultanees.
	DefaultMaxHandshakes = 8
)

var (
	ErrBadHello        = errors.New("net: message HELLO invalide")
	ErrPairingClosed   = errors.New("net: aucun appairage en cours sur le PC")
	ErrUnknownPeer     = errors.New("net: appareil inconnu (non appaire)")
	ErrPeerMismatch    = errors.New("net: le PC ne correspond pas a l'appareil attendu")
	ErrPairingRefused  = errors.New("net: appairage refuse par le PC")
	ErrBadToken        = errors.New("net: jeton d'appairage refuse")
	ErrUnexpectedFrame = errors.New("net: trame inattendue")
	ErrClosedByPeer    = errors.New("net: connexion fermee par l'autre appareil")
	ErrReplaced        = errors.New("net: connexion remplacee par une plus recente")
	ErrConnClosed      = errors.New("net: connexion fermee")
	ErrServerClosed    = errors.New("net: serveur arrete")
	ErrInvalidConfig   = errors.New("net: configuration invalide")
)

// Timeouts regroupe les delais d'une connexion ; une valeur nulle prend la
// valeur par defaut.
type Timeouts struct {
	Handshake time.Duration
	Ping      time.Duration
	Idle      time.Duration
	Write     time.Duration
}

func (t Timeouts) withDefaults() Timeouts {
	if t.Handshake <= 0 {
		t.Handshake = DefaultHandshakeTimeout
	}
	if t.Ping <= 0 {
		t.Ping = DefaultPingInterval
	}
	if t.Idle <= 0 {
		t.Idle = DefaultIdleTimeout
	}
	if t.Write <= 0 {
		t.Write = DefaultWriteTimeout
	}
	return t
}

func (t Timeouts) validate() error {
	if t.Idle <= t.Ping {
		return errors.New("le delai d'inactivite doit etre superieur a l'intervalle de PING")
	}
	return nil
}
