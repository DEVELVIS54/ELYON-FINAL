package crypto

import (
    "crypto/hmac"
    "crypto/rand"
    "crypto/sha256"
    "errors"
)

// SaltSize est la taille minimale du sel de session.
const SaltSize = 16

var (
    ErrHKDFLength = errors.New("crypto: longueur HKDF invalide")
    ErrSaltSize   = errors.New("crypto: le sel de session doit faire au moins 16 octets")
)

// HKDF implemente RFC 5869 avec HMAC-SHA256 (sans dependance externe).
func HKDF(secret, salt, info []byte, length int) ([]byte, error) {
    if length <= 0 || length > 255*sha256.Size {
        return nil, ErrHKDFLength
    }
    // Extract
    if len(salt) == 0 {
        salt = make([]byte, sha256.Size)
    }
    ext := hmac.New(sha256.New, salt)
    ext.Write(secret)
    prk := ext.Sum(nil)
    defer Zeroize(prk)

    // Expand
    okm := make([]byte, 0, length+sha256.Size)
    var t []byte
    for i := byte(1); len(okm) < length; i++ {
        h := hmac.New(sha256.New, prk)
        h.Write(t)
        h.Write(info)
        h.Write([]byte{i})
        t = h.Sum(nil)
        okm = append(okm, t...)
    }
    return okm[:length], nil
}

// GenerateKey tire une cle de 256 bits (K_master) avec crypto/rand.
func GenerateKey() ([]byte, error) {
    k := make([]byte, KeySize)
    if _, err := rand.Read(k); err != nil {
        return nil, err
    }
    return k, nil
}

// GenerateSalt tire un sel de session de 16 octets.
func GenerateSalt() ([]byte, error) {
    s := make([]byte, SaltSize)
    if _, err := rand.Read(s); err != nil {
        return nil, err
    }
    return s, nil
}

// SessionKeys contient une cle distincte par direction, ce qui evite toute
// reutilisation de nonce entre les deux sens.
type SessionKeys struct {
    PCToAndroid []byte
    AndroidToPC []byte
}

// DeriveSessionKeys derive les deux cles directionnelles a partir de K_master
// et d'un sel de session (a regenerer a chaque connexion).
func DeriveSessionKeys(kMaster, salt []byte) (*SessionKeys, error) {
    if len(kMaster) != KeySize {
        return nil, ErrKeySize
    }
    if len(salt) < SaltSize {
        return nil, ErrSaltSize
    }
    a, err := HKDF(kMaster, salt, []byte("elyon v2 pc->android"), KeySize)
    if err != nil {
        return nil, err
    }
    b, err := HKDF(kMaster, salt, []byte("elyon v2 android->pc"), KeySize)
    if err != nil {
        Zeroize(a)
        return nil, err
    }
    return &SessionKeys{PCToAndroid: a, AndroidToPC: b}, nil
}

// Zeroize efface les deux cles.
func (s *SessionKeys) Zeroize() {
    Zeroize(s.PCToAndroid)
    Zeroize(s.AndroidToPC)
}