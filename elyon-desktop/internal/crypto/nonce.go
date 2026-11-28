package crypto

import (
    "crypto/rand"
    "encoding/binary"
    "errors"
    "math"
    "sync/atomic"
)

var (
    ErrNonceExhausted = errors.New("crypto: compteur de nonce epuise, nouvelle session requise")
    ErrNonceFormat    = errors.New("crypto: format de nonce invalide")
)

// NonceGenerator produit des nonces de 96 bits :
// 4 octets aleatoires de session + compteur monotone de 64 bits.
// Un generateur par direction et par session. Le compteur ne repart jamais
// de zero avec la meme cle : en cas d'epuisement, il faut deriver de nouvelles cles.
type NonceGenerator struct {
    prefix  [4]byte
    counter atomic.Uint64
}

// NewNonceGenerator tire le prefixe de session au hasard.
func NewNonceGenerator() (*NonceGenerator, error) {
    g := &NonceGenerator{}
    if _, err := rand.Read(g.prefix[:]); err != nil {
        return nil, err
    }
    return g, nil
}

// Next renvoie le nonce suivant et la valeur du compteur utilisee (a partir de 1).
// Sur au plus 2^64-1 appels, chaque nonce est unique.
func (g *NonceGenerator) Next() ([NonceSize]byte, uint64, error) {
    var n [NonceSize]byte
    for {
        cur := g.counter.Load()
        if cur == math.MaxUint64 {
            return n, 0, ErrNonceExhausted
        }
        if g.counter.CompareAndSwap(cur, cur+1) {
            c := cur + 1
            copy(n[:4], g.prefix[:])
            binary.BigEndian.PutUint64(n[4:], c)
            return n, c, nil
        }
    }
}

// ParseNonce decompose un nonce recu en prefixe de session et compteur.
// Utile au recepteur pour verifier la monotonie (anti-rejeu).
func ParseNonce(b []byte) (prefix [4]byte, counter uint64, err error) {
    if len(b) != NonceSize {
        return prefix, 0, ErrNonceFormat
    }
    copy(prefix[:], b[:4])
    counter = binary.BigEndian.Uint64(b[4:])
    return prefix, counter, nil
}