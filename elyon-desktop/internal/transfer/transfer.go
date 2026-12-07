package transfer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"elyon/internal/protocol"
)

const (
	// DefaultAnswerTimeout : delai laisse au destinataire pour accepter.
	DefaultAnswerTimeout = 2 * time.Minute
	// DefaultStallTimeout : un transfert sans bloc pendant ce delai est annule.
	DefaultStallTimeout = time.Minute
	// DefaultMaxIncoming borne les receptions simultanees.
	DefaultMaxIncoming = 4
)

var (
	ErrClosed   = errors.New("transfer: gestionnaire ferme")
	ErrPeerGone = errors.New("transfer: appareil deconnecte")
	ErrNotFile  = errors.New("transfer: ce n'est pas un fichier ordinaire")
	ErrTooLarge = errors.New("transfer: fichier trop grand (16 Gio au plus)")
)

// CancelError indique un transfert refuse ou annule.
type CancelError struct {
	Reason Reason
	Remote bool // true si l'annulation vient de l'autre appareil
}

func (e *CancelError) Error() string {
	if e.Remote {
		return "transfert annule par l'autre appareil : " + e.Reason.String()
	}
	return "transfert annule : " + e.Reason.String()
}

// Peer est un appareil connecte (*net.Conn convient).
type Peer interface {
	PeerUUID() string
	Send(t protocol.FrameType, payload []byte) error
}

// Config decrit le gestionnaire de transferts.
type Config struct {
	// Dir renvoie le dossier de reception (cree au besoin).
	Dir func() (string, error)
	// AutoAcceptMax : les fichiers de cette taille au plus sont acceptes sans
	// demander ; 0 = toujours demander. Peut etre nil (0).
	AutoAcceptMax func() int64
	// Ask demande a l'utilisateur s'il accepte un fichier (appele dans une
	// goroutine a part). nil = refuser tout fichier non accepte d'office.
	Ask func(peer, name string, size int64) bool
	// OnReceived est appele quand un fichier est enregistre (chemin final).
	OnReceived func(peer, path string)
	// OnFailed est appele quand une reception echoue apres avoir ete acceptee.
	OnFailed func(peer, name string, err error)
	// Logf recoit des messages sans nom de fichier ni contenu. Peut etre nil.
	Logf          func(format string, args ...any)
	AnswerTimeout time.Duration
	StallTimeout  time.Duration
	MaxIncoming   int
}

type key struct {
	peer string
	id   ID
}

type incoming struct {
	peer     Peer
	offer    Offer
	name     string // nom assaini
	accepted bool
	dir      string
	tmp      string
	f        *os.File
	h        hash.Hash
	written  int64
	timer    *time.Timer
}

type reply struct {
	accepted bool
	err      error
}

// Manager gere les transferts dans les deux sens.
type Manager struct {
	cfg Config

	mu     sync.Mutex
	in     map[key]*incoming
	out    map[key]chan reply
	closed bool
}

// New cree le gestionnaire.
func New(cfg Config) *Manager {
	if cfg.AnswerTimeout <= 0 {
		cfg.AnswerTimeout = DefaultAnswerTimeout
	}
	if cfg.StallTimeout <= 0 {
		cfg.StallTimeout = DefaultStallTimeout
	}
	if cfg.MaxIncoming <= 0 {
		cfg.MaxIncoming = DefaultMaxIncoming
	}
	return &Manager{cfg: cfg, in: map[key]*incoming{}, out: map[key]chan reply{}}
}

func (m *Manager) logf(format string, args ...any) {
	if m.cfg.Logf != nil {
		m.cfg.Logf(format, args...)
	}
}

// Handle traite une trame de fichier recue de p. Renvoie false si la trame
// n'est pas une trame de fichier.
func (m *Manager) Handle(p Peer, t protocol.FrameType, payload []byte) bool {
	switch t {
	case protocol.TypeFileOffer:
		m.onOffer(p, payload)
	case protocol.TypeFileAccept:
		if id, err := ParseID(payload); err == nil {
			m.signal(key{p.PeerUUID(), id}, reply{accepted: true})
		}
	case protocol.TypeFileBlock:
		m.onBlock(p, payload)
	case protocol.TypeFileEnd:
		m.onEnd(p, payload)
	case protocol.TypeFileCancel:
		m.onCancel(p, payload)
	default:
		return false
	}
	return true
}

func (m *Manager) signal(k key, r reply) {
	m.mu.Lock()
	ch := m.out[k]
	m.mu.Unlock()
	if ch != nil {
		select {
		case ch <- r:
		default:
		}
	}
}

func (m *Manager) send(p Peer, t protocol.FrameType, payload []byte) {
	if err := p.Send(t, payload); err != nil {
		m.logf("trame de fichier 0x%02x non envoyee : %v", byte(t), err)
	}
}

func (m *Manager) onOffer(p Peer, payload []byte) {
	o, err := ParseOffer(payload)
	if err != nil {
		m.logf("proposition de fichier invalide ignoree")
		return
	}
	k := key{p.PeerUUID(), o.ID}
	m.mu.Lock()
	if m.closed || m.in[k] != nil {
		m.mu.Unlock()
		return
	}
	if len(m.in) >= m.cfg.MaxIncoming {
		m.mu.Unlock()
		m.send(p, protocol.TypeFileCancel, EncodeCancel(o.ID, ReasonBusy))
		return
	}
	in := &incoming{peer: p, offer: o, name: SafeName(o.Name)}
	m.in[k] = in
	m.mu.Unlock()

	var auto int64
	if m.cfg.AutoAcceptMax != nil {
		auto = m.cfg.AutoAcceptMax()
	}
	switch {
	case auto > 0 && o.Size <= auto:
		m.accept(k, in)
	case m.cfg.Ask == nil:
		m.drop(k, in, ReasonRefused, true, false)
	default:
		go func() {
			if m.cfg.Ask(k.peer, in.name, o.Size) {
				m.accept(k, in)
			} else {
				m.drop(k, in, ReasonRefused, true, false)
			}
		}()
	}
}

func (m *Manager) accept(k key, in *incoming) {
	m.mu.Lock()
	if m.in[k] != in || in.accepted {
		m.mu.Unlock()
		return // annule entre-temps
	}
	err := m.openLocked(in)
	if err == nil {
		in.accepted = true
		in.timer = time.AfterFunc(m.cfg.StallTimeout, func() { m.stalled(k, in) })
	}
	m.mu.Unlock()
	if err != nil {
		m.logf("reception impossible : %v", noPath(err))
		m.drop(k, in, ReasonIO, true, true)
		return
	}
	m.send(in.peer, protocol.TypeFileAccept, EncodeID(k.id))
}

func (m *Manager) openLocked(in *incoming) error {
	if m.cfg.Dir == nil {
		return errors.New("transfer: dossier de reception non configure")
	}
	dir, err := m.cfg.Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".elyon-*.part")
	if err != nil {
		return err
	}
	in.dir, in.tmp, in.f, in.h = dir, f.Name(), f, sha256.New()
	return nil
}

func (m *Manager) stalled(k key, in *incoming) {
	m.logf("reception bloquee, annulee")
	m.drop(k, in, ReasonTimeout, true, true)
}

// drop retire une reception, efface son fichier temporaire, previent
// l'envoyeur si notify, et l'application si report.
func (m *Manager) drop(k key, in *incoming, r Reason, notify, report bool) {
	m.mu.Lock()
	if m.in[k] != in {
		m.mu.Unlock()
		return
	}
	delete(m.in, k)
	in.cleanupLocked()
	m.mu.Unlock()
	if notify {
		m.send(in.peer, protocol.TypeFileCancel, EncodeCancel(k.id, r))
	}
	if report && m.cfg.OnFailed != nil {
		m.cfg.OnFailed(k.peer, in.name, &CancelError{Reason: r, Remote: !notify})
	}
}

func (in *incoming) cleanupLocked() {
	if in.timer != nil {
		in.timer.Stop()
	}
	if in.f != nil {
		in.f.Close()
		in.f = nil
	}
	if in.tmp != "" {
		os.Remove(in.tmp)
		in.tmp = ""
	}
}

func (m *Manager) onBlock(p Peer, payload []byte) {
	id, off, data, err := ParseBlock(payload)
	if err != nil {
		m.logf("bloc de fichier invalide ignore")
		return
	}
	k := key{p.PeerUUID(), id}
	m.mu.Lock()
	in := m.in[k]
	if in == nil {
		m.mu.Unlock()
		return // transfert deja termine ou annule
	}
	r := Reason(0)
	switch {
	case !in.accepted || off != in.written || int64(len(data)) > in.offer.Size-in.written:
		r = ReasonCorrupt
	default:
		if _, err := in.f.Write(data); err != nil {
			m.logf("ecriture d'un fichier recu impossible : %v", noPath(err))
			r = ReasonIO
		} else {
			in.h.Write(data)
			in.written += int64(len(data))
			in.timer.Reset(m.cfg.StallTimeout)
		}
	}
	m.mu.Unlock()
	if r != 0 {
		m.drop(k, in, r, true, true)
	}
}

func (m *Manager) onEnd(p Peer, payload []byte) {
	id, sum, err := ParseEnd(payload)
	if err != nil {
		m.logf("fin de fichier invalide ignoree")
		return
	}
	k := key{p.PeerUUID(), id}
	m.mu.Lock()
	in := m.in[k]
	if in == nil {
		m.mu.Unlock()
		return
	}
	var got [sha256.Size]byte
	if in.accepted {
		copy(got[:], in.h.Sum(nil))
	}
	if !in.accepted || in.written != in.offer.Size || got != sum {
		m.mu.Unlock()
		m.drop(k, in, ReasonCorrupt, true, true)
		return
	}
	delete(m.in, k)
	in.timer.Stop()
	err = in.f.Close()
	in.f = nil
	var path string
	if err == nil {
		path, err = moveToFree(in.tmp, in.dir, in.name)
	}
	if err != nil {
		os.Remove(in.tmp)
	}
	in.tmp = ""
	m.mu.Unlock()
	if err != nil {
		m.logf("enregistrement d'un fichier recu impossible : %v", noPath(err))
		m.send(p, protocol.TypeFileCancel, EncodeCancel(id, ReasonIO))
		if m.cfg.OnFailed != nil {
			m.cfg.OnFailed(k.peer, in.name, &CancelError{Reason: ReasonIO})
		}
		return
	}
	m.logf("fichier recu (%s)", FormatSize(in.offer.Size))
	if m.cfg.OnReceived != nil {
		m.cfg.OnReceived(k.peer, path)
	}
}

func (m *Manager) onCancel(p Peer, payload []byte) {
	id, r, err := ParseCancel(payload)
	if err != nil {
		return
	}
	k := key{p.PeerUUID(), id}
	m.signal(k, reply{err: &CancelError{Reason: r, Remote: true}})
	m.mu.Lock()
	in := m.in[k]
	accepted := in != nil && in.accepted
	m.mu.Unlock()
	if in != nil {
		m.drop(k, in, r, false, accepted)
	}
}

// PeerGone abandonne les transferts d'un appareil deconnecte.
func (m *Manager) PeerGone(peer string) {
	m.mu.Lock()
	var ins []key
	var outs []chan reply
	for k := range m.in {
		if k.peer == peer {
			ins = append(ins, k)
		}
	}
	for k, ch := range m.out {
		if k.peer == peer {
			outs = append(outs, ch)
		}
	}
	m.mu.Unlock()
	for _, k := range ins {
		m.mu.Lock()
		in := m.in[k]
		m.mu.Unlock()
		if in != nil {
			m.drop(k, in, ReasonCancelled, false, false)
		}
	}
	for _, ch := range outs {
		select {
		case ch <- reply{err: ErrPeerGone}:
		default:
		}
	}
}

// Close abandonne tous les transferts et efface les fichiers incomplets.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	for k, in := range m.in {
		delete(m.in, k)
		in.cleanupLocked()
	}
	outs := make([]chan reply, 0, len(m.out))
	for _, ch := range m.out {
		outs = append(outs, ch)
	}
	m.mu.Unlock()
	for _, ch := range outs {
		select {
		case ch <- reply{err: ErrClosed}:
		default:
		}
	}
}

// Incoming renvoie le nombre de receptions en cours.
func (m *Manager) Incoming() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.in)
}

// SendFile envoie le fichier path a p et revient quand le dernier bloc est
// parti, ou en cas de refus, d'annulation (ctx) ou d'erreur.
func (m *Manager) SendFile(ctx context.Context, p Peer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return ErrNotFile
	}
	if st.Size() > MaxFileSize {
		return ErrTooLarge
	}
	var id ID
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	offer, err := EncodeOffer(Offer{ID: id, Size: st.Size(), Name: SafeName(filepath.Base(path))})
	if err != nil {
		return err
	}
	k := key{p.PeerUUID(), id}
	ch := make(chan reply, 1)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return ErrClosed
	}
	m.out[k] = ch
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.out, k)
		m.mu.Unlock()
	}()

	cancel := func(r Reason) { m.send(p, protocol.TypeFileCancel, EncodeCancel(id, r)) }
	if err := p.Send(protocol.TypeFileOffer, offer); err != nil {
		return err
	}
	timer := time.NewTimer(m.cfg.AnswerTimeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		if !r.accepted {
			return r.err
		}
	case <-timer.C:
		cancel(ReasonTimeout)
		return &CancelError{Reason: ReasonTimeout}
	case <-ctx.Done():
		cancel(ReasonCancelled)
		return ctx.Err()
	}

	h := sha256.New()
	buf := make([]byte, BlockSize)
	for off := int64(0); off < st.Size(); {
		select {
		case r := <-ch:
			if r.err != nil {
				return r.err
			}
		case <-ctx.Done():
			cancel(ReasonCancelled)
			return ctx.Err()
		default:
		}
		n := int64(len(buf))
		if rest := st.Size() - off; rest < n {
			n = rest
		}
		if _, err := io.ReadFull(f, buf[:n]); err != nil {
			// Fichier raccourci ou illisible pendant l'envoi.
			cancel(ReasonIO)
			return fmt.Errorf("transfer: lecture du fichier : %w", err)
		}
		h.Write(buf[:n])
		block, err := EncodeBlock(id, off, buf[:n])
		if err != nil {
			return err
		}
		if err := p.Send(protocol.TypeFileBlock, block); err != nil {
			return err
		}
		off += n
	}
	var sum [sha256.Size]byte
	copy(sum[:], h.Sum(nil))
	return p.Send(protocol.TypeFileEnd, EncodeEnd(id, sum))
}

// noPath retire le chemin d'une erreur de fichier avant de la journaliser.
func noPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s : %w", pe.Op, pe.Err)
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return fmt.Errorf("%s : %w", le.Op, le.Err)
	}
	return err
}

// FormatSize ecrit une taille lisible (octets, Ko, Mo, Go).
func FormatSize(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d octets", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f Ko", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1f Mo", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f Go", float64(n)/(1<<30))
}
