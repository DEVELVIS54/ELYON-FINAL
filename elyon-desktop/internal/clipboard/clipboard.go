// Package clipboard contient la logique du presse-papiers d'Elyon : verrou
// anti-echo, assainissement du HTML, filtre des contenus sensibles (gestionnaires
// de mots de passe) et lecture/ecriture du format CF_HTML de Windows.
// Cette partie est portable et testable sans Windows ; l'ecouteur Win32 est
// dans listener_windows.go.
package clipboard

import "crypto/sha256"

// Fingerprint renvoie l'empreinte SHA-256 d'un contenu. Elle sert a reconnaitre
// un element que l'on vient d'injecter soi-meme (anti-echo).
func Fingerprint(data []byte) [32]byte {
	return sha256.Sum256(data)
}
