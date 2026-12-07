# Module pairing (Go)

Chemin : elyon-desktop/internal/pairing/

Statut : implémenté. 29 tests et 1 cible de fuzzing passent dans l'environnement de développement (avec le détecteur de courses). Le QR code a été décodé avec un lecteur indépendant (zbar). À confirmer sur le PC Windows : `go test ./internal/pairing/ -v` (30 PASS attendus) et `go run ./cmd/pairdemo` (le QR code doit se scanner).

## Rôle

Côté PC : crée la clé K_master et le jeton à usage unique, fabrique l'URI du QR code, dessine le QR code, et gère la session d'appairage (60 secondes, un seul jeton, trois essais). Les secrets sont effacés de la mémoire dès que la session se ferme.

## Fichiers

| Fichier | Contenu |
|---|---|
| pairing.go | Constantes, erreurs, NewUUID |
| offer.go | Offer : URI et ParseURI (validation stricte) |
| session.go | Session : URI, Pair, Cancel, expiration |
| keys.go | Session.SessionKeys : clés de session pour la poignée de main du module net |
| qr.go, qr_matrix.go, qr_render.go | Encodeur de QR code sans dépendance (PNG et texte) |
| cmd/pairdemo | Outil qui ouvre une session et écrit le QR code en PNG |

## Déroulement (côté PC)

1. L'utilisateur demande un appairage : NewSession crée K_master (256 bits) et un jeton (128 bits) avec crypto/rand, et démarre un minuteur de 60 secondes.
2. L'URI est encodée dans un QR code affiché à l'écran.
3. Le téléphone scanne, se connecte au PC et présente le jeton et son propre UUID.
4. Session.Pair compare le jeton en temps constant et enregistre K_master dans le coffre sous l'UUID du téléphone.
5. La session se ferme (réussite, expiration, annulation ou verrouillage), les secrets sont écrasés par des zéros et OnClose est appelé une fois.

Les messages échangés à l'étape 3 relèvent du module net (voir docs/modules/net.md).

## Spécification de l'URI (pour la version Android)

Forme : elyon://pair?v=1&ip=...&port=...&uuid=...&key=...&token=... (ordre fixe des paramètres à l'émission).

| Paramètre | Contenu | Règles |
|---|---|---|
| v | 1 | Version du format |
| ip | Adresse du PC | IPv4 ou IPv6 valide ; les deux-points d'une IPv6 sont encodés en %3A |
| port | Port TCP d'Elyon | Entier décimal sans zéro initial, de 1024 à 65535 |
| uuid | Identifiant du PC | UUID 8-4-4-4-12 en hexadécimal, normalisé en minuscules |
| key | K_master | 32 octets en base64url sans remplissage (43 caractères), encodage canonique |
| token | Jeton à usage unique | 16 octets en base64url sans remplissage (22 caractères), encodage canonique |

Règles de lecture strictes : schéma « elyon » et hôte « pair » exacts ; ni chemin, ni fragment, ni identifiants ; aucun paramètre inconnu ni dupliqué ; tous présents ; aucun espace ni caractère non ASCII ; 512 caractères au plus. Toute URI invalide est refusée en entier.

Vecteurs de test partagés : docs/testvectors/pairing-uri-vectors.json (3 URI valides avec leur forme canonique, 21 invalides). L'implémentation Android doit les passer.

## QR code

Mode octets, correction d'erreur de niveau M, versions 1 à 10 (213 octets au plus). L'URI fait environ 162 octets : version 9, 53 sur 53 modules. L'encodeur a été vérifié en décodant des QR codes de toutes les longueurs de 1 à 213 octets avec zbar.

## Garanties de la session

- 60 secondes exactement : valide à 59,999 s, expirée à 60 s.
- Trois jetons erronés verrouillent la session, même si le bon jeton est présenté ensuite.
- Le jeton est à usage unique : en cas d'appairages simultanés, un seul réussit.
- Un identifiant de téléphone invalide ou un échec d'enregistrement de la clé ne consomme pas le jeton.
- À la fermeture, K_master et le jeton sont écrasés par des zéros.
- OnClose est appelé une seule fois, hors verrou.

## API principale

| Élément | Rôle |
|---|---|
| NewSession(config) | Ouvre une session (adresse, port, UUID du PC, durée, horloge, OnClose) |
| Session.URI() | URI du QR code tant que la session est en attente |
| Session.Pair(jeton, uuidTelephone, coffre) | Valide le jeton et enregistre la clé |
| Session.Cancel(), State(), ExpiresAt() | Annulation et état |
| Session.SessionKeys(sel) | Clés de session dérivées de K_master pour le module net, sans exposer K_master ni consommer le jeton |
| ParseURI(texte), Offer.URI() | Lecture et écriture strictes de l'URI |
| EncodeQR(octets), QR.PNG(échelle), QR.Text(fondSombre) | QR code |
| NewUUID() | UUID version 4 |

## Outil pairdemo

Commande : `go run ./cmd/pairdemo` (options : -ip, -port, -png, -text, -show-uri). Il écrit elyon-pairing.png et attend 60 secondes. L'URI contient la clé de la session : ne pas publier le QR code. Sans module réseau, aucun téléphone ne peut encore se connecter.

## Tests

| Ensemble | Contenu |
|---|---|
| QR (7) | Aller-retour avec un mini-décodeur pour toutes les longueurs, frontières de version, motifs fixes, empreinte de référence, vecteur Reed-Solomon de la norme, rendu PNG et texte |
| URI (6 + fuzzing) | Vecteurs partagés, URI de référence, validation, 100 aller-retours aléatoires, normalisation IPv6, 3 000 mutations sans panique |
| Session (14) | Cas nominal, bornes d'expiration, verrouillage, identifiant invalide, échec du coffre, annulation, rappel sans interblocage, minuteur, indépendance des sessions, configuration, concurrence, coffre réel, UUID |

## Limites connues

- Le PC n'a pas encore d'identité persistante : pairdemo génère un UUID à chaque lancement. L'application devra créer l'UUID du PC une fois et le conserver dans le coffre.
- La détection d'adresse de pairdemo prend la première IPv4 privée d'une interface active ; elle peut ne pas être la bonne sur un PC à plusieurs cartes réseau (option -ip).
- Une seule session à la fois : c'est à l'appelant d'annuler la précédente avant d'en ouvrir une autre.
- Le QR code n'est pas encore affiché dans une fenêtre : PNG ou terminal seulement.
