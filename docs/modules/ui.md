# Fenêtre Elyon du PC (Go + Flutter)

Chemins : elyon-desktop/internal/ui/ (API locale, Go), elyon-desktop/cmd/elyon/uibackend.go et uiwindow_windows.go (raccordement), elyon-desktop/ui/ (fenêtre Flutter Windows).

Statut : implémenté. Go : 8 tests pour internal/ui et 6 pour le raccordement (uibackend), plus un essai de bout en bout sur le vrai elyon.exe. Flutter : 11 tests (affichage des trois onglets à trois tailles de fenêtre, états vides, QR code, paramètres, modèles). elyon_ui.exe compilé (flutter build windows --release, MSVC 14.44) et vérifié à l'écran : ouverture par l'icône, état et historique mis à jour en direct. La compilation demande la charge de travail « Développement Desktop en C++ » de Visual Studio.

## Rôle

Donner au PC une vraie fenêtre (vue d'ensemble, appairage, paramètres), inspirée de la maquette, sans toucher au principe du cahier des charges : la fenêtre n'affiche que l'interface. Le réseau P2P, la cryptographie, le presse-papiers et le coffre restent dans le service elyon.exe (section 8 : « Flutter ne contient ni réseau ni cryptographie »).

## Architecture

```
elyon.exe (service Go, zone de notification)
  ├── internal/ui : API JSON sur http://127.0.0.1:<port aléatoire>/v1
  │     jeton aléatoire de 32 octets, neuf à chaque démarrage
  └── lance elyon_ui.exe avec ELYON_UI_ADDR et ELYON_UI_TOKEN
        (clic gauche sur l'icône ou menu « Ouvrir Elyon »)

elyon_ui.exe (Flutter Windows) : affichage seulement
```

- Une seule fenêtre à la fois : un second clic la ramène au premier plan.
- Fermer la fenêtre ne coupe pas Elyon ; quitter Elyon ferme la fenêtre.
- Si « Démarrer dans la zone de notification » est désactivé, la fenêtre s'ouvre au lancement.
- elyon_ui.exe est cherché dans cet ordre : variable ELYON_UI_PATH (développement), `ui\elyon_ui.exe` puis `elyon_ui.exe` à côté d'elyon.exe, puis le dossier de compilation `ui\build\windows\x64\runner\Release\`.

## API locale (v1)

| Méthode et chemin | Rôle |
|---|---|
| GET /state | État : version, UUID du PC, port, adresses, pause, appairage, téléphones (appairés et connectés) |
| GET /events?since=N | Attend un changement (25 s au plus) et renvoie la nouvelle version : aucun polling |
| GET /history | Éléments de l'historique avec un aperçu du texte (280 caractères au plus) |
| POST /history/{id}/use | Remet l'élément dans le presse-papiers du PC et le diffuse aux téléphones |
| DELETE /history/{id} · DELETE /history | Efface un élément ou tout l'historique (écrasement par des zéros) |
| POST /pause `{"paused":bool}` | Pause ou reprise de la synchronisation |
| GET · POST · DELETE /pairing | Session d'appairage : modules du QR code (`1` noir, `0` blanc) et expiration |
| GET · PUT /settings | Paramètres de la section 7, lus strictement (config.Parse), validés, chiffrés par DPAPI |
| POST /files/send | Ouvre le sélecteur de fichier du PC puis envoie le fichier aux téléphones connectés |
| DELETE /peers/{id} · DELETE /peers | Oublie un téléphone ou tous |
| POST /quit | Quitte Elyon |

Les erreurs sont renvoyées en JSON `{"error": "..."}` : 404 (introuvable), 409 (message pour l'utilisateur), 400 (requête invalide, avec `problems` pour les paramètres).

## Sécurité

- Écoute sur 127.0.0.1 uniquement, port choisi par le système.
- Jeton de 32 octets (crypto/rand) dans l'en-tête `Authorization: Bearer`, comparé en temps constant.
- En-tête Host exigé égal à `127.0.0.1:<port>` : bloque le détournement DNS (DNS rebinding).
- Toute requête portant `Origin` ou `Sec-Fetch-Site` est refusée : une page web ouverte dans un navigateur ne peut pas piloter Elyon.
- Corps limité à 64 Kio, JSON strict (champ inconnu refusé), `Cache-Control: no-store`.
- Le contenu du presse-papiers ne quitte la mémoire que vers la fenêtre, en boucle locale, et n'est jamais journalisé. Les copies lues pour l'aperçu sont effacées aussitôt.
- Limite assumée (même modèle que DPAPI) : un programme lancé sous le même compte Windows peut lire l'environnement de la fenêtre, donc le jeton.

## Fenêtre Flutter

| Fichier | Contenu |
|---|---|
| lib/main.dart | Lecture de l'adresse et du jeton, écran « Ouvrez Elyon depuis la zone de notification » si absents |
| lib/api/client.dart, models.dart | Client HTTP (dart:io, sans proxy, boucle locale seulement) et modèles |
| lib/state/controller.dart | État tenu à jour par /events ; un seul minuteur, sur la prochaine expiration de l'historique |
| lib/ui/shell.dart | Barre du haut (identité, état, onglets adaptatifs), bandeau de message, pied de page |
| lib/ui/overview_page.dart | État, élément actif (Ctrl+V), historique RAM (Utiliser, Effacer, Purger 0x00), téléphones, réseau |
| lib/ui/pairing_page.dart | QR code de 60 s dessiné à partir des modules, décompte, déroulement, téléphones appairés |
| lib/ui/settings_page.dart | Les dix paramètres, enregistrement validé par le service, Quitter Elyon |
| lib/ui/theme.dart, widgets.dart | Thème monochrome (#FFFFFF, #000000), polices du système (Segoe UI, Cascadia Mono), logo |

Aucune dépendance en dehors du SDK Flutter ; aucune police ni ressource téléchargée.

## Adresse annoncée dans le QR code

L'appairage annonce désormais l'adresse de l'interface de la route par défaut (net.LocalIPv4s) : les cartes virtuelles (VirtualBox, Hyper-V) ont aussi des adresses privées, que le téléphone ne peut pas joindre. Le choix passe par une socket UDP « connectée » vers 192.0.2.1 (adresse de documentation), qui n'envoie aucun paquet. Sans route par défaut (point d'accès sans Internet), l'ordre des interfaces est conservé.

## Construction

```
cd elyon-desktop
go build -ldflags "-s -w -H=windowsgui" -o elyon.exe ./cmd/elyon
cd ui
flutter build windows --release
```

Pour livrer : copier le contenu de `ui\build\windows\x64\runner\Release\` (elyon_ui.exe, DLL Flutter et dossier data) dans un dossier `ui\` à côté d'elyon.exe.

## Vérifications

- `go test ./...` et `go vet ./...` (Windows 64 et 32 bits, et hors Windows).
- `flutter analyze` et `flutter test` dans elyon-desktop/ui.
- Essai de bout en bout : elyon.exe lancé avec ELYON_UI_PATH pointant vers une sonde, clic simulé sur l'icône ; la sonde a reçu une adresse 127.0.0.1 et un jeton de 43 caractères, et toutes les routes ont répondu comme attendu (401 sans jeton).
- Vérifié à l'écran (Windows 11) : vue d'ensemble, élément actif et historique mis à jour dès une copie.
- Mémoire : la fenêtre Flutter occupe environ 130 Mo tant qu'elle est ouverte ; elle se ferme sans arrêter Elyon, qui revient à son empreinte de service.
- À vérifier à la main : onglets Appairage et Paramètres avec un vrai téléphone.
