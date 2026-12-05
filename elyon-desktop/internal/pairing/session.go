package pairing

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"net"
	"sync"
	"time"

	"elyon/internal/crypto"
)

// State est l'etat d'une session d'appairage.
type State int

const (
	StatePending   State = iota // en attente du telephone
	StateUsed                   // appairage reussi
	StateExpired                // 60 secondes ecoulees
	StateCancelled              // annulee par l'utilisateur
	StateLocked                 // trop d'essais errones
)

// KeyStore enregistre la cle d'un telephone appaire (store.Store convient).
// PutKey ne doit pas conserver le tampon key : la session l'efface juste apres.
type KeyStore interface {
	PutKey(peerUUID string, key []byte) error
}

// Config decrit une session d'appairage.
type Config struct {
	IP         string
	Port       int
	DeviceUUID string
	TTL        time.Duration // 0 = DefaultTTL
	Now        func() time.Time
	// OnClose est appele une seule fois, hors verrou, quand la session se ferme
	// (par exemple pour fermer la fenetre d'appairage).
	OnClose func(State)
}

// Session est une fenetre d'appairage : un QR code valable 60 secondes, un
// seul jeton, trois essais au plus. Elle est sure pour un usage concurrent.
type Session struct {
	mu       sync.Mutex
	cfg      Config
	key      []byte
	token    []byte
	expires  time.Time
	attempts int
	state    State
	timer    *time.Timer
	notified bool
}

// NewSession cree une session avec une cle K_master et un jeton tires au hasard.
func NewSession(cfg Config) (*Session, error) {
	if cfg.TTL <= 0 {
		cfg.TTL = DefaultTTL
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	probe := Offer{IP: cfg.IP, Port: cfg.Port, DeviceUUID: cfg.DeviceUUID, Key: make([]byte, crypto.KeySize), Token: make([]byte, TokenSize)}
	if err := probe.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	key, err := crypto.GenerateKey()
	if err != nil {
		return nil, err
	}
	token := make([]byte, TokenSize)
	if _, err := rand.Read(token); err != nil {
		crypto.Zeroize(key)
		return nil, err
	}
	cfg.IP = net.ParseIP(cfg.IP).String()
	s := &Session{cfg: cfg, key: key, token: token, expires: cfg.Now().Add(cfg.TTL)}
	// Le minuteur est enregistre sous verrou : s'il se declenche tout de suite,
	// onTimer attend la fin de cette affectation.
	s.mu.Lock()
	s.timer = time.AfterFunc(cfg.TTL, s.onTimer)
	s.mu.Unlock()
	return s, nil
}

// ExpiresAt renvoie l'instant d'expiration du QR code.
func (s *Session) ExpiresAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expires
}

// State renvoie l'etat courant (en tenant compte de l'expiration).
func (s *Session) State() State {
	s.mu.Lock()
	closed := s.expireLocked()
	st := s.state
	s.mu.Unlock()
	s.notify(closed, st)
	return st
}

// URI renvoie l'URI du QR code tant que la session est en attente. Une fois
// fermee, les secrets sont detruits et ErrSessionClosed (ou ErrExpired) est renvoyee.
func (s *Session) URI() (string, error) {
	s.mu.Lock()
	closed := s.expireLocked()
	st := s.state
	var uri string
	var err error
	if st == StatePending {
		uri, err = Offer{IP: s.cfg.IP, Port: s.cfg.Port, DeviceUUID: s.cfg.DeviceUUID, Key: s.key, Token: s.token}.URI()
	} else {
		err = closedError(st)
	}
	s.mu.Unlock()
	s.notify(closed, st)
	return uri, err
}

// Pair valide le jeton presente par un telephone et enregistre sa cle. Le
// jeton n'est consomme qu'en cas de succes complet : un identifiant invalide
// ou un echec d'enregistrement ne brule pas la session. Trois jetons errones
// verrouillent la session.
func (s *Session) Pair(token []byte, peerUUID string, ks KeyStore) error {
	s.mu.Lock()
	closed := s.expireLocked()
	if s.state != StatePending {
		st := s.state
		s.mu.Unlock()
		s.notify(closed, st)
		return closedError(st)
	}
	if !uuidRe.MatchString(peerUUID) {
		s.mu.Unlock()
		return ErrInvalidPeerID
	}
	if len(token) != TokenSize || subtle.ConstantTimeCompare(token, s.token) != 1 {
		s.attempts++
		if s.attempts >= MaxAttempts {
			s.closeLocked(StateLocked)
			s.mu.Unlock()
			s.notify(true, StateLocked)
			return ErrTooManyAttempts
		}
		s.mu.Unlock()
		return ErrBadToken
	}
	if err := ks.PutKey(peerUUID, s.key); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("pairing: enregistrement de la cle: %w", err)
	}
	s.closeLocked(StateUsed)
	s.mu.Unlock()
	s.notify(true, StateUsed)
	return nil
}

// Cancel ferme la session et detruit les secrets.
func (s *Session) Cancel() {
	s.mu.Lock()
	closed := false
	if s.state == StatePending {
		s.closeLocked(StateCancelled)
		closed = true
	}
	st := s.state
	s.mu.Unlock()
	s.notify(closed, st)
}

func closedError(st State) error {
	switch st {
	case StateExpired:
		return ErrExpired
	case StateLocked:
		return ErrTooManyAttempts
	}
	return ErrSessionClosed
}

// expireLocked ferme la session si le delai est ecoule ; renvoie true si elle
// vient d'etre fermee.
func (s *Session) expireLocked() bool {
	if s.state == StatePending && !s.cfg.Now().Before(s.expires) {
		s.closeLocked(StateExpired)
		return true
	}
	return false
}

// closeLocked detruit les secrets (ecrasement par des zeros) et arrete le minuteur.
func (s *Session) closeLocked(st State) {
	s.state = st
	crypto.Zeroize(s.key)
	crypto.Zeroize(s.token)
	if s.timer != nil {
		s.timer.Stop()
	}
}

func (s *Session) onTimer() {
	s.mu.Lock()
	closed := s.expireLocked()
	st := s.state
	s.mu.Unlock()
	s.notify(closed, st)
}

// notify appelle OnClose une seule fois, hors verrou.
func (s *Session) notify(closed bool, st State) {
	if !closed || s.cfg.OnClose == nil {
		return
	}
	s.mu.Lock()
	if s.notified {
		s.mu.Unlock()
		return
	}
	s.notified = true
	s.mu.Unlock()
	s.cfg.OnClose(st)
}
