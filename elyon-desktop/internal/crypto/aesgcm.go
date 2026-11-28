// Package crypto regroupe les primitives cryptographiques d'Elyon :
// AES-256-GCM, HKDF-SHA256, nonces monotones et effacement memoire.
package crypto

import (
    "crypto/aes"
    "crypto/cipher"
    "errors"
)

const (
    KeySize   = 32 // AES-256
    NonceSize = 12 // 96 bits
    TagSize   = 16 // 128 bits
)

var (
    ErrKeySize   = errors.New("crypto: la cle doit faire 32 octets")
    ErrNonceSize = errors.New("crypto: le nonce doit faire 12 octets")
    ErrAuth      = errors.New("crypto: authentification echouee")
)

// AEAD enveloppe AES-256-GCM. L'implementation de la bibliotheque standard
// utilise AES-NI quand le processeur le permet.
type AEAD struct {
    gcm cipher.AEAD
}

// NewAEAD cree un chiffreur AES-256-GCM a partir d'une cle de 32 octets.
func NewAEAD(key []byte) (*AEAD, error) {
    if len(key) != KeySize {
        return nil, ErrKeySize
    }
    block, err := aes.NewCipher(key)
    if err != nil {
        return nil, err
    }
    gcm, err := cipher.NewGCM(block)
    if err != nil {
        return nil, err
    }
    return &AEAD{gcm: gcm}, nil
}

// Seal chiffre et authentifie. Le resultat est ciphertext || tag (16 octets).
// aad est authentifie mais pas chiffre (en-tete de la trame).
func (a *AEAD) Seal(nonce, plaintext, aad []byte) ([]byte, error) {
    if len(nonce) != NonceSize {
        return nil, ErrNonceSize
    }
    return a.gcm.Seal(nil, nonce, plaintext, aad), nil
}

// Open verifie le tag puis dechiffre. Toute alteration du texte chiffre,
// de l'AAD, du nonce ou de la cle renvoie ErrAuth.
func (a *AEAD) Open(nonce, ciphertext, aad []byte) ([]byte, error) {
    if len(nonce) != NonceSize {
        return nil, ErrNonceSize
    }
    if len(ciphertext) < TagSize {
        return nil, ErrAuth
    }
    plaintext, err := a.gcm.Open(nil, nonce, ciphertext, aad)
    if err != nil {
        return nil, ErrAuth
    }
    return plaintext, nil
}