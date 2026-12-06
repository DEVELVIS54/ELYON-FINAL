# Module store (Go)

Chemin : elyon-desktop/internal/store/

Statut : implémenté. 20 tests portables passent dans l'environnement de développement. Les 7 tests qui utilisent le vrai DPAPI de Windows n'ont pas pu y être exécutés : à confirmer sur le PC Windows avec `go test ./internal/store/ -v -count=1` (26 PASS et 1 SKIP attendus).

## Rôle

Conserve les secrets d'Elyon (clé K_master de chaque téléphone appairé, paramètres) dans un fichier local. Chaque secret est chiffré avant d'être écrit : aucun secret n'est jamais écrit en clair sur le disque. Sous Windows, le chiffrement est fait par DPAPI.

## Fichiers

| Fichier | Contenu |
|---|---|
| store.go | Store : Put, Get, Delete, List, paramètres, clés des pairs |
| dpapi_windows.go | Protecteur DPAPI (CryptProtectData, CryptUnprotectData) |
| dpapi_other.go | Hors Windows : ErrUnsupported |
| store_test.go, store_more_test.go | 20 tests portables (protecteur de test AES-GCM) |
| dpapi_windows_test.go | 7 tests avec le vrai DPAPI, dans des dossiers temporaires |

## Fichier de données

Emplacement par défaut : %LOCALAPPDATA%\Elyon\secrets.dat. Contenu : un JSON `{"version":1,"entries":{nom: blob chiffré en base64}}`. Les noms sont visibles, les valeurs ne le sont pas.

| Nom | Contenu |
|---|---|
| settings | Paramètres (JSON de config), chiffrés |
| kmaster/<uuid du téléphone> | Clé K_master de 32 octets |

Limites : 128 secrets, 16 Kio par secret, 4 Mio pour le fichier, noms de 1 à 128 caractères parmi lettres, chiffres et . _ : / -

## Garanties

- Le fichier ne contient jamais le secret en clair, ni en hexadécimal, ni en base64 (testé).
- Chaque blob est lié à son nom par l'entropie « elyon-store-v1:<nom> » : un blob copié sous un autre nom est refusé (testé avec le vrai DPAPI).
- Un blob altéré est détecté.
- L'écriture est atomique (fichier temporaire puis renommage) ; si elle échoue, l'état en mémoire est annulé et aucun fichier temporaire ne reste.
- Un fichier corrompu n'est jamais écrasé : Open renvoie ErrCorrupt.
- Des paramètres illisibles ou invalides ne sont jamais remplacés en silence.
- Les copies déchiffrées sont effacées par l'appelant (crypto.Zeroize) ; DPAPI efface sa mémoire de sortie.

## API

| Élément | Rôle |
|---|---|
| OpenDefault() | Ouvre le coffre standard (DPAPI, dossier d'Elyon) |
| Open(dossier, protecteur) | Ouvre un coffre (utile pour les tests) |
| Put, Get, Delete, List | Gestion des secrets |
| SaveSettings, LoadSettings | Paramètres (valeurs par défaut s'il n'y en a pas encore) |
| PutKey, GetKey, DeleteKey | Clé K_master d'un téléphone, identifié par son UUID |

## Limites connues

- DPAPI protège contre un autre utilisateur Windows ou le vol du disque, pas contre un programme malveillant lancé sous le même compte, qui peut lui aussi demander le déchiffrement.
- Les blobs ne se déchiffrent que par le même utilisateur sur la même machine : après une réinstallation de Windows ou la perte du profil, Get renvoie ErrDecrypt et il faut ré-appairer les téléphones.
- Aucune protection contre deux processus qui écrivent en même temps le même fichier : Elyon devra n'avoir qu'une seule instance.
- Hors Windows, le coffre standard n'existe pas (ErrUnsupported).