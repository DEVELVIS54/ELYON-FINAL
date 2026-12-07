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

## Mémoire (budget de la section 2 : 8 à 20 Mo)

Au démarrage, `tuneMemory` (cmd/elyon/memory.go) fixe une limite mémoire souple de 16 Mio (`debug.SetMemoryLimit`) et un ramasse-miettes plus fréquent (`GOGC=50`). Les copies du presse-papiers sont converties plusieurs fois (UTF-16 vers UTF-8, normalisation, charge utile, historique) ; sans limite, Go garde ces tampons et les rend lentement à Windows. Les variables GOGC et GOMEMLIMIT restent prioritaires pour les mesures.

Mesures du 7 décembre 2026 (Windows 11, `scripts\measure.ps1`) :

| Situation | Jeu de travail privé | Mémoire privée engagée | CPU |
|---|---|---|---|
| Au repos, historique vide | 4,1 à 5,1 Mo | 14 Mo | 0 % |
| Historique plein (5 Mio), sans limite | 28,4 Mo | 38,6 Mo | 0 % |
| Historique plein (5 Mio), avec limite | 15,5 Mo | 26,2 Mo | 0 % |

Le jeu de travail privé est la colonne « Mémoire » du Gestionnaire des tâches : c'est l'indicateur du budget. Les « octets privés » (48 Mo au repos) comptent en plus la part que Windows engage pour les DLL système chargées (shell32, user32, gdi32), commune à toute application de la zone de notification ; ce n'est pas de la mémoire d'Elyon.

## Pare-feu Windows

`scripts\firewall.ps1`, à lancer en administrateur à l'installation (section 11 : « ouverture du port à l'installation ») :

- autorise en entrée, pour elyon.exe seulement, TCP 41234 et UDP 5353 (mDNS), depuis le sous-réseau local uniquement ;
- par défaut sur les réseaux Privés et de domaine ; `-AllowPublic` pour les réseaux Publics (déconseillé : classer plutôt le Wi-Fi de la maison en réseau Privé) ;
- retire les règles « Bloquer » créées par Windows quand sa demande a été refusée ou fermée (elles l'emportent sur toute autorisation) et les règles orphelines (elyon.exe disparus, par exemple ceux de `go run`) ;
- `-Status` liste les règles qui concernent Elyon, `-Uninstall` retire les siennes.

L'onglet Appairage de la fenêtre rappelle cette procédure quand le téléphone ne se connecte pas.
