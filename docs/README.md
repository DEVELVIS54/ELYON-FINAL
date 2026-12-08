# Documentation du projet Elyon

Elyon synchronise le presse-papiers et transfère des fichiers entre un PC Windows 11 (Go) et un smartphone Android (Kotlin + Flutter), en pair-à-pair, chiffré (AES-256-GCM), sans cloud.

## Index

| Document | Contenu |
|---|---|
| ARCHITECTURE.md | Vue d'ensemble : couches, structure du dépôt, principes |
| protocol.md | Spécification du protocole (format binaire, anti-rejeu) |
| cahier-des-charges-v2.md | Cahier des charges v2 |
| modules/crypto.md | Module crypto (Go) |
| modules/protocol.md | Module protocol (Go) |
| modules/history.md | Module history (Go) |
| modules/clipboard.md | Module clipboard (Go) |
| modules/config.md | Module config (Go) |
| modules/store.md | Module store (Go) |
| modules/pairing.md | Module pairing (Go), avec la spécification de l'URI |
| modules/net.md | Module net (Go), avec la spécification de la poignée de main et de l'annonce mDNS |
| modules/tray.md | Module tray (Go) : icône de la zone de notification |
| modules/transfer.md | Module transfer (Go), avec la spécification des trames de fichier |
| modules/app.md | Application Windows (cmd/elyon), avec le contenu des trames presse-papiers |
| modules/android.md | Application Android : architecture, correspondance avec le Go, essais de bout en bout |
| sprint0.md | Sprint 0 : validations Android sur émulateur (tuile, Doze, latence) |
| modules/ui.md | Fenêtre du PC : API locale (Go) et interface Flutter Windows |

## État d'avancement

| Module | Plateforme | Statut |
|---|---|---|
| crypto | PC (Go) | Validé (10 tests) |
| protocol | PC (Go) | Validé (16 tests) ; ajout des types FILE_ACCEPT (0x23) et FILE_CANCEL (0x24) |
| history | PC (Go) | Validé (16 tests) |
| clipboard | PC (Go) | Validé (24 tests + 7 tests d'intégration Windows) ; ajout payload.go (3 tests) à confirmer |
| config | PC (Go) | Implémenté (10 tests) ; validation Windows à confirmer |
| store | PC (Go) | Implémenté (20 tests portables + 7 tests DPAPI) ; validation Windows à confirmer |
| pairing | PC (Go) | Implémenté (29 tests + fuzzing, dont SessionKeys pour le module net) ; validation Windows à confirmer |
| net | PC (Go) | Implémenté (35 tests + fuzzing) ; validation Windows à confirmer, puis avec le téléphone |
| tray | PC (Go) | Implémenté (3 tests, menu Envoyer un fichier) ; vérification visuelle sous Windows à faire |
| main (cmd/elyon) | PC (Go) | Validé sous Windows : lancement, icône et version intégrées, budget mémoire mesuré (15,5 Mo historique plein), script de pare-feu |
| transfer | PC (Go) | Implémenté (17 tests) ; essai réel avec le téléphone à faire |
| ui (fenêtre du PC) | PC (Go + Flutter) | Implémenté (Go : 14 tests + essai de bout en bout ; Flutter : 11 tests) ; elyon_ui.exe compilé et vérifié à l'écran ; essai avec le téléphone à faire |
| Sprint 0 Android | Émulateur (API 35) | Validé sur émulateur : tuile, refus de lecture en arrière-plan, notification du PC, Doze, latence p95 4,5 ms ; à refaire sur le téléphone (voir sprint0.md) |
| Android (Kotlin + Flutter) | Mobile | Implémenté (21 tests Kotlin, 6 tests Flutter) et validé de bout en bout sur émulateur avec elyon.exe ; service seul 16 Mo (interface Flutter dans un processus à part) ; essais sur téléphone réel à faire (voir modules/android.md) |

## Détecteur de courses

Validé le 7 décembre 2026 : `go test -race ./...` sans aucune course, y compris les 7 tests sur le vrai presse-papiers et trois répétitions des modules concurrents (net, pairing, history, ui, transfer, cmd/elyon). Compilateur C : MinGW-w64 64 bits (WinLibs, gcc 16.2) ; le Clang de Visual Studio et les MinGW 32 bits ne conviennent pas.

## Conventions de travail

- Le code est livré sous forme de scripts PowerShell à coller dans le terminal de VS Code ; chaque script fixe lui-même le dossier du projet.
- Après chaque module : gofmt, go vet, go test, puis commit et push.
- Une fiche est ajoutée dans docs/modules/ à chaque module terminé, et le tableau ci-dessus est mis à jour.

## Commandes utiles

Depuis le dossier elyon-desktop :

- go test ./... -count=1 (tous les tests)
- go vet ./... (analyse statique)
- gofmt -l ./internal ./cmd (fichiers mal formatés)
- go run ./cmd/elyon (lancer Elyon)
- powershell -File scripts\measure.ps1 (mémoire et CPU d'Elyon en cours d'exécution)
- powershell -File scripts\race.ps1 (tests sous le détecteur de courses ; -Clipboard pour le vrai presse-papiers ; demande MinGW-w64 64 bits)
- powershell -File scripts\firewall.ps1 (règles du pare-feu, en administrateur ; -Status pour les lister)
- go run ./cmd/mkicon (régénérer l'icône et les ressources Windows d'elyon.exe)

Depuis le dossier elyon-mobile :

- flutter analyze et flutter test
- android\gradlew :app:testDebugUnitTest (tests Kotlin sur les vecteurs partagés)
- flutter build apk --release --split-per-abi --obfuscate --split-debug-info=build/symbols

Depuis le dossier elyon-desktop/ui :

- flutter analyze et flutter test
- flutter build windows --release (fenêtre elyon_ui.exe)
