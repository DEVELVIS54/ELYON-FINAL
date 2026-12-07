package net

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"
)

const (
	DefaultMinBackoff = time.Second
	DefaultMaxBackoff = 30 * time.Second
)

// Reconnector maintient une connexion vers le PC (cote telephone) : a chaque
// coupure, il essaie la derniere adresse connue, puis les adresses trouvees
// par mDNS, puis attend (1 s, 2 s, 4 s... jusqu'a 30 s) avant de recommencer.
// Il n'y a aucune scrutation : il attend la fin de la connexion, la fin de
// l'attente ou un appel a Kick (changement de reseau).
type Reconnector struct {
	// Dial ouvre une connexion vers une adresse "ip:port" (en general net.Dial
	// avec la DialConfig du telephone).
	Dial func(ctx context.Context, addr string) (*Conn, error)
	// Lookup renvoie les adresses du PC trouvees par mDNS. Peut etre nil.
	Lookup func(ctx context.Context) ([]string, error)
	// LastAddr est la derniere adresse ayant fonctionne.
	LastAddr string
	// OnConnected est appele a chaque connexion reussie (pour memoriser addr).
	OnConnected func(c *Conn, addr string)
	MinBackoff  time.Duration
	MaxBackoff  time.Duration

	mu   sync.Mutex
	kick chan struct{}
}

// IsPermanent indique une erreur qui ne se corrige pas en reessayant : le PC
// attendu ne connait plus le telephone (desappairage) ou la configuration est
// invalide. ErrPeerMismatch n'est pas permanente : un autre PC a pu reprendre
// l'adresse, la recherche continue par mDNS.
func IsPermanent(err error) bool {
	return errors.Is(err, ErrUnknownPeer) || errors.Is(err, ErrInvalidConfig)
}

// Kick interrompt l'attente en cours et relance une tentative immediatement.
func (r *Reconnector) Kick() {
	ch := r.kickChan()
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (r *Reconnector) kickChan() chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kick == nil {
		r.kick = make(chan struct{}, 1)
	}
	return r.kick
}

// Run boucle jusqu'a l'annulation de ctx (renvoie ctx.Err()) ou une erreur
// permanente (renvoyee telle quelle).
func (r *Reconnector) Run(ctx context.Context) error {
	minB, maxB := r.MinBackoff, r.MaxBackoff
	if minB <= 0 {
		minB = DefaultMinBackoff
	}
	if maxB < minB {
		maxB = max(DefaultMaxBackoff, minB)
	}
	kick := r.kickChan()
	backoff := minB
	for {
		c, addr, err := r.attempt(ctx)
		if ctx.Err() != nil {
			if c != nil {
				c.Close()
			}
			return ctx.Err()
		}
		if err != nil && IsPermanent(err) {
			return err
		}
		if c != nil {
			r.LastAddr = addr
			backoff = minB
			if r.OnConnected != nil {
				r.OnConnected(c, addr)
			}
			select {
			case <-c.Done():
				continue // reconnexion immediate
			case <-ctx.Done():
				c.Close()
				return ctx.Err()
			}
		}
		// Attente avec un alea de +/- 20 % pour eviter les tentatives synchronisees.
		wait := time.Duration(float64(backoff) * (0.8 + 0.4*rand.Float64()))
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-kick:
			timer.Stop()
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
		backoff = min(2*backoff, maxB)
	}
}

// attempt essaie la derniere adresse, puis les adresses mDNS.
func (r *Reconnector) attempt(ctx context.Context) (*Conn, string, error) {
	var lastErr error
	tried := map[string]bool{}
	if r.LastAddr != "" {
		tried[r.LastAddr] = true
		c, err := r.Dial(ctx, r.LastAddr)
		if err == nil {
			return c, r.LastAddr, nil
		}
		if IsPermanent(err) || ctx.Err() != nil {
			return nil, "", err
		}
		lastErr = err
	}
	if r.Lookup != nil {
		addrs, err := r.Lookup(ctx)
		if err != nil && lastErr == nil {
			lastErr = err
		}
		for _, a := range addrs {
			if tried[a] {
				continue
			}
			tried[a] = true
			c, err := r.Dial(ctx, a)
			if err == nil {
				return c, a, nil
			}
			if IsPermanent(err) || ctx.Err() != nil {
				return nil, "", err
			}
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("net: aucune adresse a essayer")
	}
	return nil, "", lastErr
}
