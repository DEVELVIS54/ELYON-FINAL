# Module crypto (Go)

Chemin : elyon-desktop/internal/crypto/

Statut : validé, 10 tests passent (go test ./internal/crypto/ -v).

## Rôle

Fournit les primitives cryptographiques utilisées par tout le projet : chiffrement authentifié, dérivation de clés, nonces et effacement mémoire. Aucune dépendance externe : uniquement la bibliothèque standard de Go.

## Fichiers

| Fichier | Contenu |
|---|---|
| aesgcm.go | AEAD : NewAEAD, Seal, Open (AES-256-GCM) |
| nonce.go | NonceGenerator (préfixe de session + compteur 64 bits), ParseNonce |
| hkdf.go | HKDF (RFC 5869), GenerateKey, GenerateSalt, DeriveSessionKeys |
| zeroize.go | Zeroize (écrasement par 0x00) |
| crypto_test.go | Tests unitaires et vecteurs de test |

## Constantes

| Nom | Valeur |
|---|---|
| KeySize | 32 octets (AES-256) |
| NonceSize | 12 octets (96 bits) |
| TagSize | 16 octets (128 bits) |
| SaltSize | 16 octets (minimum) |

## Utilisation

    kMaster, _ := crypto.GenerateKey()            // une seule fois, à l'appairage

    salt, _ := crypto.GenerateSalt()              // à chaque connexion
    keys, _ := crypto.DeriveSessionKeys(kMaster, salt)
    defer keys.Zeroize()

    aead, _ := crypto.NewAEAD(keys.PCToAndroid)
    nonces, _ := crypto.NewNonceGenerator()

    nonce, _, _ := nonces.Next()
    ct, _ := aead.Seal(nonce[:], []byte("texte"), aad)   // ct = chiffré + tag

## Décisions de conception

- Une clé par direction : deux clés distinctes (PC vers Android, Android vers PC) évitent toute réutilisation de nonce entre les deux sens.
- Dérivation par session : K_master ne chiffre jamais directement, chaque connexion dérive de nouvelles clés avec un sel frais.
- Nonce = 4 octets aléatoires + compteur 64 bits : le compteur ne repart jamais de zéro, à l'épuisement Next renvoie ErrNonceExhausted et il faut une nouvelle session.
- HKDF écrit à la main : évite une dépendance externe, sa conformité est prouvée par le vecteur de la RFC 5869.
- Erreur d'authentification unique : Open renvoie toujours ErrAuth en cas d'échec, sans détail exploitable.

## Tests

| Test | Vérifie |
|---|---|
| TestAESGCMKnownAnswer | Vecteur AES-256-GCM du NIST (cas 16) |
| TestHKDFKnownAnswer | Vecteur RFC 5869 (cas 1) |
| TestSealOpenRoundTrip | Aller-retour chiffrement et déchiffrement |
| TestOpenRejectsTampering | Rejet d'un texte, d'une AAD, d'un nonce ou d'une clé modifiés |
| TestInvalidSizes | Rejet des clés et nonces de mauvaise taille |
| TestNonceGenerator | 10 000 nonces uniques, compteur monotone, préfixe stable |
| TestNonceExhaustion | Détection de l'épuisement du compteur |
| TestDeriveSessionKeys | Clés déterministes, distinctes par direction et par sel |
| TestGenerators, TestZeroize | Tirages aléatoires et effacement |

Les vecteurs sont dans docs/testvectors/aes-gcm-vectors.json. La version Kotlin lira le même fichier.

## Limites connues

- Zeroize écrase le tableau d'octets, mais Go ne garantit pas l'absence de copies antérieures (pile, ramasse-miettes). On réduit donc la durée de vie et le nombre de copies des secrets.
- L'anti-rejeu (fenêtre de temps, ordre des compteurs) n'est pas dans ce module : il est dans internal/protocol.