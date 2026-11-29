package protocol

import (
	"sync"
	"time"
)

// DefaultWindow est la tolerance d'horodatage (+/- 30 secondes).
const DefaultWindow = 30 * time.Second

// ReplayGuard protege un sens de communication contre le rejeu.
// Il exige : un horodatage dans la fenetre, le meme prefixe de session que
// la premiere trame, et un seq strictement croissant (TCP conserve l'ordre).
// L'etat n'est modifie que si toutes les verifications reussissent.
type ReplayGuard struct {
	mu      sync.Mutex
	window  time.Duration
	now     func() time.Time
	started bool
	prefix  [4]byte
	lastSeq uint64
}

// NewReplayGuard cree une garde. now peut etre nil (horloge systeme).
func NewReplayGuard(window time.Duration, now func() time.Time) *ReplayGuard {
	if now == nil {
		now = time.Now
	}
	return &ReplayGuard{window: window, now: now}
}

// Check valide une trame deja authentifiee. Toute erreur doit entrainer la
// coupure immediate de la connexion.
func (g *ReplayGuard) Check(prefix [4]byte, seq uint64, timestampMs int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	diff := g.now().UnixMilli() - timestampMs
	if diff < 0 {
		diff = -diff
	}
	if diff > g.window.Milliseconds() {
		return ErrStale
	}
	if g.started && prefix != g.prefix {
		return ErrSessionMismatch
	}
	if seq <= g.lastSeq {
		return ErrReplay
	}
	g.started = true
	g.prefix = prefix
	g.lastSeq = seq
	return nil
}
