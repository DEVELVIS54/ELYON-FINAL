# Module tray (Go)

Chemin : elyon-desktop/internal/tray/

Statut : implémenté. 3 tests portables passent ; la partie Win32 compile pour Windows et se vérifie à la main (voir plus bas).

## Rôle

Affiche Elyon dans la zone de notification de Windows : icône, info-bulle d'état, menu contextuel, notifications (bulles) et fenêtre du QR code d'appairage. Le module ne prend aucune décision : il transmet les choix du menu à l'application (cmd/elyon) et affiche l'état qu'elle lui donne.

## Fichiers

| Fichier | Contenu |
|---|---|
| tray.go | Partie portable : commandes, état, texte d'état, info-bulle, contenu du menu |
| tray_windows.go | Icône (Shell_NotifyIconW), menu, bulles, fenêtre du QR code (dessin GDI), confirmation |
| win32_windows.go | Constantes, fonctions et structures Win32 (syscall, sans dépendance) |
| openfile_windows.go | Boîte de choix de fichier (GetOpenFileNameW) |
| tray_other.go | Remplaçants hors Windows (Run renvoie ErrUnsupported) |
| tray_test.go | Tests de la partie portable |

## API

| Élément | Rôle |
|---|---|
| New(Config) | Crée l'icône (Config.OnCommand, Config.OnQRClosed) |
| Run(ready) | Affiche l'icône et fait tourner la boucle de messages jusqu'à Stop ; ready reçoit l'erreur de création |
| SetState(State) / State() | État affiché : téléphones connectés et appairés, pause, appairage en cours |
| Notify(titre, texte) | Bulle de notification |
| ShowQR(qr, taille, titre) / CloseQR() | Fenêtre du QR code (toujours au premier plan) |
| Confirm(texte) | Question oui/non |
| OpenFile(titre) | Boîte de choix d'un fichier ; renvoie le chemin, ou false si annulée |
| Stop() | Retire l'icône et termine Run |

Toutes les méthodes sauf Run peuvent être appelées depuis n'importe quelle goroutine : elles postent un message à la fenêtre cachée de l'icône. OnCommand et OnQRClosed sont appelés dans une goroutine à part, pour ne jamais bloquer la boucle de messages.

## Menu

1. Ligne d'état (grisée) : « Aucun telephone appaire », « Aucun telephone connecte », « 1 telephone connecte » ou « N telephones connectes ».
2. Appairer un telephone... (grisé pendant un appairage)
3. Envoyer un fichier... (grisé sans téléphone connecté ; ouvre la boîte de choix de fichier de Windows)
4. Mettre la synchronisation en pause (cochée en pause)
5. Vider l'historique
6. Oublier les telephones appaires (grisé sans téléphone appairé, demande confirmation)
7. Quitter Elyon

## Sécurité

- Le QR code contient K_master : il est dessiné en mémoire (GDI, 8 pixels par module, marge de 4 modules) et n'est jamais écrit sur disque. La fenêtre et la matrice sont oubliées dès la fermeture.
- Fermer la fenêtre du QR code annule l'appairage (OnQRClosed).
- Un nouvel appairage qui remplace le précédent ne perd pas le nouveau QR code (CloseQR suivi de ShowQR est géré).
- Si l'Explorateur redémarre (message TaskbarCreated), l'icône est remise en place.

## Vérification sous Windows

1. `go test ./internal/tray/ -v` : 3 PASS.
2. `go run ./cmd/elyon` : l'icône apparaît, le menu s'ouvre au clic droit, « Appairer un telephone... » affiche le QR code, sa fermeture annule l'appairage, « Quitter Elyon » retire l'icône.

L'icône assets/elyon.ico est vide pour l'instant : l'icône par défaut de Windows est utilisée.
