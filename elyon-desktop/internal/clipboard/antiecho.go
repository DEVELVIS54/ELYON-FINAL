package clipboard

import (
	"sync"
	"time"
)

// DefaultEchoWindow est la duree du verrou anti-echo (400 ms).
const DefaultEchoWindow = 400 * time.Millisecond

// AntiEcho evite de renvoyer a l'emetteur un element que l'on vient d'injecter
// localement. Apres l'injection d'un element distant, on memorise son empreinte
// pendant la fenetre ; l'observateur ignore les evenements qui portent cette
// empreinte. Toute autre copie (nouvelle copie manuelle) leve immediatement le
// verrou.
type AntiEcho struct {
	mu     sync.Mutex
	window time.Duration
	now    func() time.Time
	hashes [][32]byte
	until  time.Time
}

// NewAntiEcho cree un verrou. window <= 0 donne DefaultEchoWindow ; now peut
// etre nil (horloge systeme).
func NewAntiEcho(window time.Duration, now func() time.Time) *AntiEcho {
	if window <= 0 {
		window = DefaultEchoWindow
	}
	if now == nil {
		now = time.Now
	}
	return &AntiEcho{window: window, now: now}
}

// Suppress arme le verrou pour les empreintes donnees (par exemple celle du
// texte et celle du HTML injectes en meme temps).
func (a *AntiEcho) Suppress(hashes ...[32]byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.hashes = append(a.hashes[:0], hashes...)
	a.until = a.now().Add(a.window)
}

// ShouldIgnore indique si un evenement local doit etre ignore. Il renvoie true
// tant que le verrou est actif et que l'empreinte correspond. Une empreinte
// differente, ou la fin de la fenetre, desarme le verrou.
func (a *AntiEcho) ShouldIgnore(h [32]byte) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.hashes) == 0 {
		return false
	}
	if !a.now().Before(a.until) {
		a.resetLocked()
		return false
	}
	for _, x := range a.hashes {
		if x == h {
			return true
		}
	}
	a.resetLocked()
	return false
}

// Reset desarme le verrou.
func (a *AntiEcho) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.resetLocked()
}

func (a *AntiEcho) resetLocked() {
	a.hashes = a.hashes[:0]
	a.until = time.Time{}
}
