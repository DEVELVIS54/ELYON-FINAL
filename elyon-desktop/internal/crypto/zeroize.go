package crypto

import "runtime"

// Zeroize ecrase b avec des zeros (0x00).
// Limite : Go ne garantit pas l'absence de copies anterieures en memoire
// (pile, GC). On limite donc la duree de vie et le nombre de copies des secrets.
func Zeroize(b []byte) {
    for i := range b {
        b[i] = 0
    }
    runtime.KeepAlive(b)
}