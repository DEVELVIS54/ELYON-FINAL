# Application Windows (cmd/elyon)

Chemin : elyon-desktop/cmd/elyon/

Statut : implémenté. 20 tests portables passent (avec le détecteur de courses) ; le programme compile pour Windows. À confirmer sur le PC : lancement, icône, appairage, puis échange avec le téléphone quand la partie Android existera.

## Rôle

Point d'entrée d'Elyon sur le PC. Il relie le presse-papiers (clipboard), le serveur réseau et l'annonce mDNS (net), l'historique (history), le coffre DPAPI et les paramètres (store, config), l'appairage (pairing) et l'icône (tray).

## Fichiers

| Fichier | Contenu |
|---|---|
| app.go | Logique portable : envoi des copies, réception, relais, pause, direction, appairage en cours |
| main_windows.go | Démarrage, instance unique, journal, serveur, mDNS, presse-papiers, menu, arrêt |
| logwriter.go | Écrivain de journal borné |
| main_other.go | Hors Windows : message d'erreur |
| app_test.go | 20 tests |

## Démarrage

1. Journal ouvert dans %LOCALAPPDATA%\Elyon\elyon.log (renommé en elyon.log.old au-delà de 1 Mio, 1 Mio au plus par session).
2. Instance unique : mutex nommé `Local\Elyon-v2-instance` ; une seconde instance affiche « Elyon est deja lance » et s'arrête.
3. Coffre DPAPI (store.OpenDefault), paramètres (valeurs par défaut si illisibles, sans écraser le fichier), UUID du PC lu dans le coffre sous le nom `device-uuid` ou créé au premier lancement.
4. Historique en mémoire avec la durée de conservation des paramètres.
5. Serveur TCP sur le port des paramètres (41234 par défaut) ; un port occupé arrête Elyon avec un message.
6. Annonce mDNS ; un échec est journalisé mais n'arrête pas Elyon.
7. Écoute du presse-papiers, puis icône (boucle de messages sur le fil principal).

« Quitter Elyon » arrête dans l'ordre inverse : icône, presse-papiers, mDNS (avec annonce d'au revoir), serveur, historique (effacé), journal.

## Règles de synchronisation

| Situation | PC vers téléphone | Téléphone vers PC | Relais vers les autres téléphones |
|---|---|---|---|
| direction both | oui | oui | oui |
| direction pc-to-phone | oui | non (ignoré) | non |
| direction phone-to-pc | non | oui | non |
| pause | non | non | non |

- rich_text à false : seul le texte part et arrive ; une copie sans texte (HTML seul) est ignorée.
- Une copie reçue est écrite dans le presse-papiers (le verrou anti-écho évite de la renvoyer), ajoutée à l'historique puis relayée aux autres téléphones, jamais à son expéditeur.
- Une écriture du presse-papiers qui échoue n'est ni gardée ni relayée.
- Les trames de fichier (0x20 à 0x24) vont au module transfer (docs/modules/transfer.md). La pause et la direction ne concernent que le presse-papiers.

## Fichiers

- Menu « Envoyer un fichier... » : le fichier choisi part vers tous les téléphones connectés ; une bulle annonce le résultat.
- Réception : accepté d'office jusqu'à files.auto_accept_max_bytes (10 Mio par défaut), sinon Elyon demande. Le fichier arrive dans files.receive_dir (Téléchargements\Elyon par défaut), sans jamais écraser un fichier existant.
- Une déconnexion abandonne les transferts du téléphone ; « Quitter Elyon » abandonne tous les transferts et efface les fichiers incomplets.

## Contenu des trames presse-papiers (spécification pour Android)

Ajout au module clipboard : payload.go (EncodePayload, DecodePayload, 3 tests) et le fichier de vecteurs docs/testvectors/clip-payload-vectors.json.

| Trame | Contenu en clair (avant chiffrement) |
|---|---|
| CLIP_TEXT 0x10 | texte UTF-8, non vide |
| CLIP_RICH_TEXT 0x11 | longueur du texte (u32 big-endian) ‖ texte UTF-8 (peut être vide) ‖ HTML assaini UTF-8 (jamais vide) |

Texte et HTML font 1 Mio au plus chacun. Une copie avec HTML vide part en CLIP_TEXT. Tout contenu mal formé (UTF-8 invalide, longueur incohérente, trop grand) est rejeté.

## Journal

Le journal ne contient ni contenu du presse-papiers, ni clé, ni URI d'appairage ; les téléphones y sont désignés par les 8 premiers caractères de leur UUID.

## Vérification sous Windows

1. `go test ./cmd/elyon/ -v` : 20 PASS.
2. `go run ./cmd/elyon` puis le scénario de docs/modules/tray.md.
3. Pour un exécutable sans fenêtre de console : `go build -ldflags "-H=windowsgui" -o elyon.exe ./cmd/elyon`.
4. Au premier lancement, Windows demande l'autorisation du pare-feu : cocher « Réseaux privés ».
