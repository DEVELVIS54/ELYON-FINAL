package net

import (
	"context"
	"fmt"
	"net"
	"time"

	"elyon/internal/crypto"
	"elyon/internal/protocol"
)

// DialConfig decrit une connexion cote telephone. Le client Go est la
// reference du comportement attendu sur Android et sert aux tests.
type DialConfig struct {
	// DeviceUUID est l'UUID du telephone.
	DeviceUUID string
	// PeerUUID est l'UUID attendu du PC (celui du QR code).
	PeerUUID string
	// Key est K_master (32 octets). Elle n'est pas modifiee.
	Key []byte
	// Token, s'il est present (16 octets), demande un appairage (mode PAIR).
	Token     []byte
	OnMessage Handler
	// OnClose est appele une fois, a la fermeture de la connexion etablie.
	OnClose  func(c *Conn)
	Timeouts Timeouts
}

// Dial ouvre une connexion TCP (TCP_NODELAY), effectue la poignee de main et
// demarre la connexion.
func Dial(ctx context.Context, addr string, cfg DialConfig) (*Conn, error) {
	self, err := NormalizeUUID(cfg.DeviceUUID)
	if err != nil {
		return nil, err
	}
	peer, err := NormalizeUUID(cfg.PeerUUID)
	if err != nil {
		return nil, err
	}
	if len(cfg.Key) != crypto.KeySize {
		return nil, fmt.Errorf("%w: K_master de 32 octets attendue", ErrInvalidConfig)
	}
	t := cfg.Timeouts.withDefaults()
	if err := t.validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	d := net.Dialer{Timeout: t.Handshake}
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	setNoDelay(raw)
	// L'annulation du contexte interrompt la poignee de main.
	stop := context.AfterFunc(ctx, func() { raw.SetDeadline(time.Unix(1, 0)) })
	c, err := clientHandshake(raw, self, peer, cfg, t)
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		raw.Close()
		return nil, err
	}
	_ = raw.SetDeadline(time.Time{})
	c.start(cfg.OnMessage, cfg.OnClose)
	return c, nil
}

func clientHandshake(raw net.Conn, self, peer string, cfg DialConfig, t Timeouts) (*Conn, error) {
	if err := raw.SetDeadline(time.Now().Add(t.Handshake)); err != nil {
		return nil, err
	}
	pair := cfg.Token != nil
	mode := ModeResume
	if pair {
		mode = ModePair
	}
	salt, err := newHalfSalt()
	if err != nil {
		return nil, err
	}
	if err := writeHello(raw, Hello{Code: byte(mode), UUID: self, Salt: salt}); err != nil {
		return nil, err
	}
	sh, err := readHello(raw)
	if err != nil {
		return nil, err
	}
	// L'identite du PC est verifiee avant le statut : un autre PC Elyon qui a
	// repris l'adresse IP ne doit pas faire croire a un desappairage.
	if sh.UUID != peer {
		return nil, ErrPeerMismatch
	}
	switch Status(sh.Code) {
	case StatusOK:
	case StatusNoPairing:
		return nil, ErrPairingClosed
	case StatusUnknownPeer:
		return nil, ErrUnknownPeer
	default:
		return nil, fmt.Errorf("%w: statut %d", ErrBadHello, sh.Code)
	}
	keys, err := crypto.DeriveSessionKeys(cfg.Key, SessionSaltOf(salt, sh.Salt))
	if err != nil {
		return nil, err
	}
	c, err := connFromKeys(raw, peer, keys, false, t)
	if err != nil {
		return nil, err
	}
	if pair {
		ack, err := EncodePairAck(cfg.Token, self)
		if err != nil {
			return nil, err
		}
		if err := c.sender.Send(raw, protocol.TypePairAck, ack); err != nil {
			return nil, err
		}
		m, err := c.recv.Receive(raw)
		if err != nil {
			return nil, err
		}
		if m.Type != protocol.TypePairAck || len(m.Payload) != pairReplySize {
			return nil, ErrUnexpectedFrame
		}
		switch m.Payload[0] {
		case PairOK:
			return c, nil
		case PairBadToken:
			return nil, ErrBadToken
		}
		return nil, ErrPairingRefused
	}
	if err := c.sender.Send(raw, protocol.TypePing, nil); err != nil {
		return nil, err
	}
	m, err := c.recv.Receive(raw)
	if err != nil {
		return nil, err
	}
	if m.Type != protocol.TypePing {
		return nil, ErrUnexpectedFrame
	}
	return c, nil
}
