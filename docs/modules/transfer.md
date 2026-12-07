# Module transfer (Go)

Chemin : elyon-desktop/internal/transfer/

Statut : implémenté. 17 tests passent (avec le détecteur de courses, cinq passes de suite) ; compile pour Windows. À confirmer : `go test ./internal/transfer/ -v` sur le PC, puis un essai réel avec le téléphone.

## Rôle

Envoie et reçoit des fichiers sur une connexion Elyon déjà chiffrée (module net). Le module ne connaît ni l'icône ni les paramètres : l'application lui donne le dossier de réception, la limite d'acceptation automatique et la question à poser à l'utilisateur.

## Fichiers

| Fichier | Contenu |
|---|---|
| frames.go | Format des cinq trames de fichier, raisons d'annulation |
| names.go | Nom de fichier sans danger (SafeName), enregistrement sans écraser |
| transfer.go | Manager : envoi (SendFile), réception (Handle), délais, nettoyage |
| frames_test.go, transfer_test.go | 17 tests, dont les vecteurs partagés avec Android |

## Déroulement

1. L'envoyeur propose le fichier : FILE_OFFER.
2. Le destinataire répond FILE_ACCEPT, ou FILE_CANCEL avec la raison 0x01 (refusé). Sans réponse au bout de 2 minutes, l'envoyeur annule (raison 0x07).
3. L'envoyeur envoie les blocs dans l'ordre (FILE_BLOCK, 256 Kio pour le PC, 1 Mio au plus), puis FILE_END avec l'empreinte SHA-256 du fichier entier.
4. Le destinataire vérifie la taille et l'empreinte, puis enregistre le fichier. Sinon, il efface tout et répond FILE_CANCEL (raison 0x06).

Chaque côté peut envoyer FILE_CANCEL à tout moment. Après FILE_CANCEL, l'autre côté oublie le transfert sans répondre. Une trame qui concerne un transfert inconnu est ignorée.

## Format des trames (spécification pour Android)

Entiers en big-endian. L'identifiant (16 octets aléatoires) est choisi par l'envoyeur.

| Trame | Contenu en clair |
|---|---|
| FILE_OFFER 0x20 | id (16) ‖ taille (u64) ‖ longueur du nom (u16, 1 à 255) ‖ nom UTF-8 |
| FILE_ACCEPT 0x23 | id (16) |
| FILE_BLOCK 0x21 | id (16) ‖ position (u64) ‖ données (1 octet à 1 Mio) |
| FILE_END 0x22 | id (16) ‖ SHA-256 du fichier (32) |
| FILE_CANCEL 0x24 | id (16) ‖ raison (1) |

Taille maximale d'un fichier : 16 Gio. Vecteurs : docs/testvectors/transfer-vectors.json (générés par un script Python indépendant).

| Raison | Sens |
|---|---|
| 0x01 | Refusé par l'utilisateur |
| 0x02 | Annulé par l'utilisateur |
| 0x03 | Trop de transferts en cours (4 réceptions au plus) |
| 0x04 | Fichier trop grand |
| 0x05 | Erreur de lecture ou d'écriture |
| 0x06 | Bloc hors ordre, taille ou empreinte fausse |
| 0x07 | Pas de réponse, ou aucun bloc pendant 1 minute |

## Réception sur le PC

- Accepté d'office jusqu'à files.auto_accept_max_bytes, sinon Elyon pose la question (0 = toujours demander).
- Le fichier s'écrit dans un fichier temporaire caché (.elyon-*.part) du dossier de réception, effacé en cas d'échec, d'annulation, de déconnexion ou d'arrêt d'Elyon.
- Le nom reçu est assaini : pas de chemin, pas de caractère interdit ni de contrôle, pas de nom réservé de Windows (CON, NUL, COM1...), pas de point initial ni de point ou d'espace final.
- Un fichier existant n'est jamais écrasé : « photo.jpg » devient « photo (1).jpg », « photo (2).jpg »...
- Les journaux ne contiennent ni nom ni chemin de fichier, seulement la taille.
