package net

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"elyon/internal/crypto"
	"elyon/internal/protocol"
)

// Handler recoit les messages applicatifs (texte, fichiers) d'une connexion.
// Il est appele dans la goroutine de lecture, dans l'ordre d'arrivee : il doit
// rendre la main rapidement (copier le message et traiter ailleurs si besoin).
type Handler func(c *Conn, m *protocol.Message)

// Conn est une connexion etablie et authentifiee avec un appareil appaire.
// Send peut etre appele depuis plusieurs goroutines.
type Conn struct {
	raw     net.Conn
	peer    string
	sender  *protocol.Sender
	recv    *protocol.Receiver
	t       Timeouts
	w       *deadlineWriter
	timerMu sync.Mutex
	ping    *time.Timer

	closeOnce sync.Once
	done      chan struct{}
	errMu     sync.Mutex
	err       error
}

// deadlineWriter fixe une echeance avant chaque ecriture ; il est appele sous
// le verrou du Sender, donc une seule ecriture a la fois.
type deadlineWriter struct {
	c net.Conn
	d time.Duration
}

func (w *deadlineWriter) Write(p []byte) (int, error) {
	if err := w.c.SetWriteDeadline(time.Now().Add(w.d)); err != nil {
		return 0, err
	}
	return w.c.Write(p)
}

// newConn cree une connexion a partir des cles du sens emission et reception.
func newConn(raw net.Conn, peer string, sendKey, recvKey []byte, t Timeouts) (*Conn, error) {
	s, err := protocol.NewSender(sendKey)
	if err != nil {
		return nil, err
	}
	r, err := protocol.NewReceiver(recvKey)
	if err != nil {
		return nil, err
	}
	return &Conn{
		raw: raw, peer: peer, sender: s, recv: r, t: t,
		w:    &deadlineWriter{c: raw, d: t.Write},
		done: make(chan struct{}),
	}, nil
}

// connFromKeys cree la connexion selon le role (PC ou telephone) et efface les cles.
func connFromKeys(raw net.Conn, peer string, keys *crypto.SessionKeys, isPC bool, t Timeouts) (*Conn, error) {
	defer zeroKeys(keys)
	if isPC {
		return newConn(raw, peer, keys.PCToAndroid, keys.AndroidToPC, t)
	}
	return newConn(raw, peer, keys.AndroidToPC, keys.PCToAndroid, t)
}

// PeerUUID renvoie l'UUID de l'autre appareil.
func (c *Conn) PeerUUID() string { return c.peer }

// RemoteAddr renvoie l'adresse de l'autre appareil.
func (c *Conn) RemoteAddr() net.Addr { return c.raw.RemoteAddr() }

// Done est ferme quand la connexion est terminee.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err renvoie la cause de la fermeture (nil tant que la connexion est ouverte).
func (c *Conn) Err() error {
	c.errMu.Lock()
	defer c.errMu.Unlock()
	return c.err
}

// Send chiffre et envoie un message applicatif. PAIR_ACK, PING et CLOSE sont
// reserves au module net.
func (c *Conn) Send(t protocol.FrameType, payload []byte) error {
	switch t {
	case protocol.TypePairAck, protocol.TypePing, protocol.TypeClose:
		return ErrUnexpectedFrame
	}
	return c.send(t, payload)
}

func (c *Conn) send(t protocol.FrameType, payload []byte) error {
	select {
	case <-c.done:
		return ErrConnClosed
	default:
	}
	if err := c.sender.Send(c.w, t, payload); err != nil {
		c.closeWith(err, false)
		return err
	}
	c.resetPing()
	return nil
}

// receive lit une trame avec l'echeance d'inactivite.
func (c *Conn) receive(timeout time.Duration) (*protocol.Message, error) {
	if err := c.raw.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	return c.recv.Receive(c.raw)
}

// start lance le keepalive et la boucle de lecture.
func (c *Conn) start(h Handler, onClose func(*Conn)) {
	c.timerMu.Lock()
	c.ping = time.AfterFunc(c.t.Ping, c.onPing)
	c.timerMu.Unlock()
	go c.readLoop(h, onClose)
}

func (c *Conn) readLoop(h Handler, onClose func(*Conn)) {
	defer func() {
		if onClose != nil {
			onClose(c)
		}
	}()
	for {
		m, err := c.receive(c.t.Idle)
		if err != nil {
			c.closeWith(err, false)
			return
		}
		switch m.Type {
		case protocol.TypePing:
			// Rien a faire : l'echeance d'inactivite repart a la prochaine lecture.
		case protocol.TypeClose:
			c.closeWith(ErrClosedByPeer, false)
			return
		case protocol.TypePairAck:
			c.closeWith(ErrUnexpectedFrame, false)
			return
		default:
			if h != nil {
				h(c, m)
			}
		}
	}
}

func (c *Conn) onPing() {
	select {
	case <-c.done:
		return
	default:
	}
	_ = c.send(protocol.TypePing, nil)
}

func (c *Conn) resetPing() {
	c.timerMu.Lock()
	if c.ping != nil {
		c.ping.Reset(c.t.Ping)
	}
	c.timerMu.Unlock()
}

// Close envoie CLOSE (sans attendre plus d'une seconde) puis ferme la connexion.
func (c *Conn) Close() error {
	c.closeWith(ErrConnClosed, true)
	return nil
}

func (c *Conn) closeWith(cause error, sendClose bool) {
	c.closeOnce.Do(func() {
		if cause == nil || errors.Is(cause, io.EOF) {
			cause = ErrClosedByPeer
		}
		c.errMu.Lock()
		c.err = cause
		c.errMu.Unlock()
		c.timerMu.Lock()
		if c.ping != nil {
			c.ping.Stop()
		}
		c.timerMu.Unlock()
		if sendClose {
			_ = c.raw.SetWriteDeadline(time.Now().Add(time.Second))
			_ = c.sender.Send(c.raw, protocol.TypeClose, nil)
		}
		_ = c.raw.Close()
		close(c.done)
	})
}
