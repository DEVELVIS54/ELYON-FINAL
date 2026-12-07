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
| main (cmd/elyon) | PC (Go) | Implémenté (20 tests) ; lancement sous Windows à confirmer |
| transfer | PC (Go) | Implémenté (17 tests) ; essai réel avec le téléphone à faire |
| Android (Kotlin) | Mobile | En attente du téléphone |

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
