# Spécification du protocole Elyon (version 1)

Ce document est la référence unique pour les implémentations Go (PC) et Kotlin (Android). Les deux doivent produire exactement les mêmes octets (voir docs/testvectors/frame-vectors.json).

## Principes

- Un flux TCP persistant par paire d'appareils.
- Une clé AES-256 distincte par sens (PC vers Android, Android vers PC), dérivée de K_master par HKDF (voir docs/modules/crypto.md).
- Chaque sens a son propre compteur de nonce et son propre contrôle anti-rejeu.
- Tous les entiers sont en big-endian.

## Format d'une trame

| Offset | Taille | Champ | Description |
|---|---|---|---|
| 0 | 2 | magic | 0x45 0x4C (EL) |
| 2 | 1 | version | 1 |
| 3 | 1 | type | voir la table des types |
| 4 | 8 | seq | compteur monotone, égal au compteur du nonce |
| 12 | 8 | timestamp_ms | horloge de l'émetteur, en millisecondes Unix |
| 20 | 4 | length | taille du texte chiffré, tag de 16 octets inclus |
| 24 | 12 | nonce | 4 octets aléatoires de session + compteur 64 bits |
| 36 | length | chiffré + tag | AES-256-GCM |

Les 24 premiers octets forment l'en-tête, utilisé tel quel comme AAD (données authentifiées non chiffrées). Taille minimale d'une trame : 52 octets (message vide).

## Types de trames

| Valeur | Nom | Rôle |
|---|---|---|
| 0x01 | PAIR_ACK | Accusé d'appairage |
| 0x10 | CLIP_TEXT | Texte brut |
| 0x11 | CLIP_RICH_TEXT | Texte enrichi (HTML assaini) |
| 0x20 | FILE_OFFER | Proposition de fichier |
| 0x21 | FILE_BLOCK | Bloc de fichier |
| 0x22 | FILE_END | Fin de fichier |
| 0x23 | FILE_ACCEPT | Fichier accepté par le destinataire |
| 0x24 | FILE_CANCEL | Fichier refusé ou transfert annulé |
| 0x30 | PING | Keepalive |
| 0x3F | CLOSE | Fermeture propre |

Le format du contenu (payload) de chaque type est défini par les modules concernés (clipboard, transfer).

## Émission

1. Prendre le prochain nonce du sens : préfixe de session + compteur (à partir de 1). seq prend la valeur du compteur.
2. Construire l'en-tête avec type, seq, timestamp_ms et length = taille du message + 16.
3. Chiffrer le message avec AES-256-GCM : clé du sens, nonce, AAD = en-tête.
4. Envoyer en-tête, nonce, puis chiffré avec tag.
5. Les étapes 1 à 4 se font sous un verrou : l'ordre des seq doit être l'ordre d'écriture.

## Réception (dans cet ordre)

1. Lire 24 octets, vérifier magic, version, type connu, 16 <= length <= 2 Mio + 16. Refuser avant toute allocation de mémoire.
2. Lire le nonce et le chiffré (12 + length octets).
3. Vérifier que le compteur du nonce est égal à seq.
4. Déchiffrer et vérifier le tag (AAD = en-tête).
5. Seulement après une authentification réussie : vérifier |horloge locale - timestamp_ms| <= 30 s, le même préfixe de session que la première trame, et seq strictement supérieur au dernier accepté.
6. Mettre à jour l'état anti-rejeu uniquement si tout a réussi.

Toute erreur coupe immédiatement la connexion.

## Limites et valeurs

| Élément | Valeur |
|---|---|
| Taille maximale d'un message en clair | 2 Mio |
| Fenêtre d'horodatage | ± 30 secondes |
| Recommandation pour les blocs de fichier | 256 Ko à 1 Mo |

## Prérequis d'horloge

La fenêtre de ± 30 s suppose que les horloges du PC et du téléphone sont à moins de 30 secondes d'écart. Les deux appareils se synchronisent normalement par Internet ; en Hotspot sans Internet, une dérive importante provoquera des coupures de connexion.
