package net

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"elyon/internal/crypto"
	"elyon/internal/pairing"
	"elyon/internal/protocol"
)

// KeyStore donne acces aux cles K_master des telephones appaires
// (store.Store convient).
type KeyStore interface {
	GetKey(peerUUID string) ([]byte, error)
	PutKey(peerUUID string, key []byte) error
}

// PairingSession est une session d'appairage en attente (pairing.Session convient).
type PairingSession interface {
	SessionKeys(salt []byte) (*crypto.SessionKeys, error)
	Pair(token []byte, peerUUID string, ks pairing.KeyStore) error
}

// ServerConfig decrit le serveur du PC.
type ServerConfig struct {
	// Addr est l'adresse d'ecoute, par exemple ":41234".
	Addr string
	// DeviceUUID est l'UUID du PC (celui du QR code).
	DeviceUUID string
	// Keys est le coffre des cles K_master.
	Keys KeyStore
	// Pairing renvoie la session d'appairage en cours, ou nil. Peut etre nil.
	Pairing func() PairingSession
	// OnConnect est appele quand un telephone est authentifie (appairage ou
	// reconnexion). paired vaut true lors d'un nouvel appairage.
	OnConnect func(c *Conn, paired bool)
	// OnMessage recoit les messages applicatifs (voir Handler).
	OnMessage Handler
	// OnDisconnect est appele une fois par connexion etablie, a sa fermeture.
	OnDisconnect func(c *Conn, err error)
	// Logf recoit des messages de diagnostic sans donnees personnelles. Peut etre nil.
	Logf     func(format string, args ...any)
	Timeouts Timeouts
	// MaxHandshakes borne les poignees de main simultanees (0 = 8).
	MaxHandshakes int
}

// Server accepte les connexions des telephones.
type Server struct {
	cfg   ServerConfig
	t     Timeouts
	slots chan struct{}

	mu     sync.Mutex
	ln     net.Listener
	conns  map[string]*Conn
	raw    map[net.Conn]struct{} // connexions en cours de poignee de main
	closed bool
	wg     sync.WaitGroup
}

// NewServer valide la configuration.
func NewServer(cfg ServerConfig) (*Server, error) {
	id, err := NormalizeUUID(cfg.DeviceUUID)
	if err != nil {
		return nil, err
	}
	cfg.DeviceUUID = id
	if cfg.Keys == nil {
		return nil, fmt.Errorf("%w: coffre de cles absent", ErrInvalidConfig)
	}
	t := cfg.Timeouts.withDefaults()
	if err := t.validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	if cfg.MaxHandshakes <= 0 {
		cfg.MaxHandshakes = DefaultMaxHandshakes
	}
	return &Server{
		cfg: cfg, t: t,
		slots: make(chan struct{}, cfg.MaxHandshakes),
		conns: map[string]*Conn{},
		raw:   map[net.Conn]struct{}{},
	}, nil
}

// ListenAndServe ecoute sur cfg.Addr puis appelle Serve.
func (s *Server) ListenAndServe() error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	return s.Serve(ln)
}

// Serve accepte les connexions jusqu'a Close (renvoie alors ErrServerClosed).
func (s *Server) Serve(ln net.Listener) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		ln.Close()
		return ErrServerClosed
	}
	s.ln = ln
	s.mu.Unlock()

	var delay time.Duration
	for {
		raw, err := ln.Accept()
		if err != nil {
			if s.isClosed() {
				return ErrServerClosed
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				// Erreur passagere (trop de fichiers ouverts...) : courte pause.
				delay = min(max(2*delay, 5*time.Millisecond), time.Second)
				time.Sleep(delay)
				continue
			}
			return err
		}
		delay = 0
		select {
		case s.slots <- struct{}{}:
		default:
			s.logf("net: trop de poignees de main simultanees, connexion refusee")
			s.refuse(raw, StatusBusy)
			continue
		}
		if !s.track(raw) {
			<-s.slots
			raw.Close()
			continue
		}
		s.wg.Add(1)
		go s.handle(raw)
	}
}

// Addr renvoie l'adresse d'ecoute (nil avant Serve).
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return nil
	}
	return s.ln.Addr()
}

// Port renvoie le port d'ecoute (0 avant Serve).
func (s *Server) Port() int {
	if a, ok := s.Addr().(*net.TCPAddr); ok {
		return a.Port
	}
	return 0
}

// Conn renvoie la connexion etablie avec un telephone, ou nil.
func (s *Server) Conn(peerUUID string) *Conn {
	id, err := NormalizeUUID(peerUUID)
	if err != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns[id]
}

// Conns renvoie les connexions etablies.
func (s *Server) Conns() []*Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Conn, 0, len(s.conns))
	for _, c := range s.conns {
		out = append(out, c)
	}
	return out
}

// Broadcast envoie un message a tous les telephones connectes et renvoie le
// nombre d'envois reussis.
func (s *Server) Broadcast(t protocol.FrameType, payload []byte) int {
	n := 0
	for _, c := range s.Conns() {
		if c.Send(t, payload) == nil {
			n++
		}
	}
	return n
}

// Disconnect ferme la connexion d'un telephone (par exemple apres un desappairage).
func (s *Server) Disconnect(peerUUID string) {
	if c := s.Conn(peerUUID); c != nil {
		c.Close()
	}
}

// Close arrete l'ecoute, ferme toutes les connexions (avec CLOSE) et attend
// la fin des goroutines.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	ln := s.ln
	conns := make([]*Conn, 0, len(s.conns))
	for _, c := range s.conns {
		conns = append(conns, c)
	}
	for r := range s.raw {
		r.Close()
	}
	s.mu.Unlock()
	if ln != nil {
		ln.Close()
	}
	for _, c := range conns {
		c.Close()
	}
	s.wg.Wait()
	return nil
}

func (s *Server) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *Server) track(raw net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.raw[raw] = struct{}{}
	return true
}

func (s *Server) untrack(raw net.Conn) {
	s.mu.Lock()
	delete(s.raw, raw)
	s.mu.Unlock()
}

func (s *Server) logf(format string, args ...any) {
	if s.cfg.Logf != nil {
		s.cfg.Logf(format, args...)
	}
}

func setNoDelay(raw net.Conn) {
	if tc, ok := raw.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
}

// refuse envoie un HELLO de refus puis ferme.
func (s *Server) refuse(raw net.Conn, st Status) {
	_ = raw.SetWriteDeadline(time.Now().Add(time.Second))
	_ = writeHello(raw, Hello{Code: byte(st), UUID: s.cfg.DeviceUUID})
	raw.Close()
}

func (s *Server) handle(raw net.Conn) {
	defer s.wg.Done()
	setNoDelay(raw)
	c, paired, err := s.handshake(raw)
	s.untrack(raw)
	<-s.slots
	if err != nil {
		s.logf("net: poignee de main echouee : %v", err)
		raw.Close()
		return
	}
	_ = raw.SetDeadline(time.Time{})

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		c.Close()
		return
	}
	old := s.conns[c.peer]
	s.conns[c.peer] = c
	s.wg.Add(1)
	s.mu.Unlock()
	if old != nil {
		old.closeWith(ErrReplaced, true)
	}

	if s.cfg.OnConnect != nil {
		s.cfg.OnConnect(c, paired)
	}
	c.start(s.cfg.OnMessage, s.onConnClosed)
}

func (s *Server) onConnClosed(c *Conn) {
	defer s.wg.Done()
	s.mu.Lock()
	if s.conns[c.peer] == c {
		delete(s.conns, c.peer)
	}
	s.mu.Unlock()
	if s.cfg.OnDisconnect != nil {
		s.cfg.OnDisconnect(c, c.Err())
	}
}

// handshake : HELLO du telephone, HELLO du PC, puis PAIR_ACK (appairage) ou
// PING (reconnexion) dans chaque sens.
func (s *Server) handshake(raw net.Conn) (*Conn, bool, error) {
	if err := raw.SetDeadline(time.Now().Add(s.t.Handshake)); err != nil {
		return nil, false, err
	}
	hello, err := readHello(raw)
	if err != nil {
		return nil, false, err
	}
	switch Mode(hello.Code) {
	case ModePair:
		return s.pairHandshake(raw, hello)
	case ModeResume:
		c, err := s.resumeHandshake(raw, hello)
		return c, false, err
	}
	return nil, false, ErrBadHello
}

func (s *Server) serverHello() (Hello, error) {
	salt, err := newHalfSalt()
	return Hello{Code: byte(StatusOK), UUID: s.cfg.DeviceUUID, Salt: salt}, err
}

func (s *Server) resumeHandshake(raw net.Conn, hello Hello) (*Conn, error) {
	kMaster, err := s.cfg.Keys.GetKey(hello.UUID)
	if err != nil {
		s.refuse(raw, StatusUnknownPeer)
		return nil, ErrUnknownPeer
	}
	defer crypto.Zeroize(kMaster)
	sh, err := s.serverHello()
	if err != nil {
		return nil, err
	}
	keys, err := crypto.DeriveSessionKeys(kMaster, SessionSaltOf(hello.Salt, sh.Salt))
	if err != nil {
		return nil, err
	}
	c, err := connFromKeys(raw, hello.UUID, keys, true, s.t)
	if err != nil {
		return nil, err
	}
	if err := writeHello(raw, sh); err != nil {
		return nil, err
	}
	// Confirmation de cle : le telephone envoie un PING chiffre, le PC repond.
	m, err := c.recv.Receive(raw)
	if err != nil {
		return nil, err
	}
	if m.Type != protocol.TypePing {
		return nil, ErrUnexpectedFrame
	}
	if err := c.sender.Send(raw, protocol.TypePing, nil); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *Server) pairHandshake(raw net.Conn, hello Hello) (*Conn, bool, error) {
	var sess PairingSession
	if s.cfg.Pairing != nil {
		sess = s.cfg.Pairing()
	}
	if sess == nil {
		s.refuse(raw, StatusNoPairing)
		return nil, false, ErrPairingClosed
	}
	sh, err := s.serverHello()
	if err != nil {
		return nil, false, err
	}
	keys, err := sess.SessionKeys(SessionSaltOf(hello.Salt, sh.Salt))
	if err != nil {
		s.refuse(raw, StatusNoPairing)
		return nil, false, ErrPairingClosed
	}
	c, err := connFromKeys(raw, hello.UUID, keys, true, s.t)
	if err != nil {
		return nil, false, err
	}
	if err := writeHello(raw, sh); err != nil {
		return nil, false, err
	}
	// Le PAIR_ACK du telephone est chiffre avec K_master : le dechiffrer prouve
	// que le telephone a lu le QR code. Il contient le jeton et son UUID.
	m, err := c.recv.Receive(raw)
	if err != nil {
		return nil, false, err
	}
	if m.Type != protocol.TypePairAck {
		return nil, false, ErrUnexpectedFrame
	}
	token, phoneUUID, err := ParsePairAck(m.Payload)
	if err != nil {
		return nil, false, err
	}
	defer crypto.Zeroize(m.Payload)
	if phoneUUID != hello.UUID {
		return nil, false, ErrUnexpectedFrame
	}
	if err := sess.Pair(token, phoneUUID, s.cfg.Keys); err != nil {
		code := PairRefused
		if errors.Is(err, pairing.ErrBadToken) {
			code = PairBadToken
		}
		_ = c.sender.Send(raw, protocol.TypePairAck, []byte{code})
		return nil, false, fmt.Errorf("appairage refuse (code %s): %w", strconv.Itoa(int(code)), err)
	}
	if err := c.sender.Send(raw, protocol.TypePairAck, []byte{PairOK}); err != nil {
		return nil, false, err
	}
	return c, true, nil
}
