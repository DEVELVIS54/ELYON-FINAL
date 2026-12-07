package pairing

import "elyon/internal/crypto"

// SessionKeys derive les cles de session (une par sens) a partir de la cle
// K_master de la session en attente et d'un sel de session. K_master ne sort
// jamais de la session : le module net s'en sert pour dechiffrer le PAIR_ACK
// du telephone avant d'appeler Pair. Cet appel ne consomme pas le jeton et ne
// compte pas comme un essai. Une session fermee renvoie la meme erreur que URI.
func (s *Session) SessionKeys(salt []byte) (*crypto.SessionKeys, error) {
	s.mu.Lock()
	closed := s.expireLocked()
	st := s.state
	var keys *crypto.SessionKeys
	var err error
	if st == StatePending {
		keys, err = crypto.DeriveSessionKeys(s.key, salt)
	} else {
		err = closedError(st)
	}
	s.mu.Unlock()
	s.notify(closed, st)
	return keys, err
}
