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

## État d'avancement

| Module | Plateforme | Statut |
|---|---|---|
| crypto | PC (Go) | Validé (10 tests) |
| protocol | PC (Go) | Validé (16 tests) |
| history | PC (Go) | Validé (16 tests) |
| clipboard | PC (Go) | Validé (24 tests + 7 tests d'intégration Windows) |
| store, config | PC (Go) | À faire |
| pairing, tray | PC (Go) | À faire |
| net | PC (Go) | À faire (validation avec le téléphone) |
| transfer | PC (Go) | À faire |
| Android (Kotlin) | Mobile | En attente du téléphone |

## Conventions de travail

- Le code est livré sous forme de scripts PowerShell à coller dans le terminal de VS Code ; chaque script fixe lui-même le dossier du projet.
- Après chaque module : gofmt, go vet, go test, puis commit et push.
- Une fiche est ajoutée dans docs/modules/ à chaque module terminé, et le tableau ci-dessus est mis à jour.

## Commandes utiles

Depuis le dossier elyon-desktop :

- go test ./... -count=1 (tous les tests)
- go vet ./... (analyse statique)
- gofmt -l ./internal (fichiers mal formatés)