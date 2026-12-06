# Module config (Go)

Chemin : elyon-desktop/internal/config/

Statut : implémenté. 10 tests passent dans l'environnement de développement. À confirmer sur le PC Windows : `go test ./internal/config/ -v`.

## Rôle

Définit les paramètres d'Elyon sur le PC, leurs valeurs par défaut (celles du cahier des charges) et leur validation. Un fichier de paramètres invalide est refusé, jamais corrigé en silence. Aucune dépendance externe.

## Fichiers

| Fichier | Contenu |
|---|---|
| config.go | Settings, Default, Parse, Marshal, Validate, erreurs |
| config_test.go | Tests unitaires |

## Paramètres

| Clé JSON | Défaut | Valeurs autorisées |
|---|---|---|
| version | 1 | 1 |
| sync.direction | "both" | "both", "pc-to-phone", "phone-to-pc" |
| sync.rich_text | true | booléen |
| files.auto_accept_max_bytes | 10485760 (10 Mio) | 0 à 1073741824 ; 0 = toujours demander |
| files.receive_dir | "" (Downloads\Elyon du profil) | 260 caractères au plus, sans caractère de contrôle, sans segment ".." |
| network.port | 41234 | 1024 à 65535 |
| network.auto_reconnect | true | booléen |
| security.filter_password_managers | true | booléen |
| security.history_ttl | "1h" | "15m", "1h", "session" (jusqu'à la fermeture ou la purge manuelle) |
| system.start_in_tray | true | booléen |
| system.discreet_notifications | true | booléen |

## API

| Élément | Rôle |
|---|---|
| Default() | Valeurs par défaut |
| Parse(octets) | Lit du JSON : champs absents = valeurs par défaut, tout le reste est contrôlé |
| Settings.Marshal() | Valide puis encode en JSON indenté |
| Settings.Validate() | Renvoie une erreur listant tous les problèmes à la fois |
| HistoryTTLDuration() | Durée de vie de l'historique (0 = pas d'expiration) |
| ReceiveDirOrDefault(home) | Dossier de réception, ou Downloads\Elyon du dossier personnel |

## Décisions de conception

- Lecture stricte : un champ inconnu, un mauvais type, des données après l'objet JSON ou une valeur hors limites provoquent une erreur.
- Un fichier écrit par une version plus récente d'Elyon est refusé (pas de retour en arrière silencieux).
- Les champs absents gardent leur valeur par défaut : un fichier partiel est valide.
- Le format JSON exact est figé par un test (« golden ») : tout changement accidentel est détecté.

## Tests

| Test | Vérifie |
|---|---|
| TestDefaultMatchesSpecification | Valeurs par défaut conformes au cahier des charges |
| TestGoldenJSON | Format JSON figé |
| TestParseKeepsDefaultsForMissingFields | Fichiers vides et partiels |
| TestParseRejectsBadInput | JSON invalide, champs inconnus, mauvais types, données superflues, version future, fichier trop gros |
| TestValidateRejectsOutOfRangeValues | 15 valeurs hors limites refusées |
| TestValidateAcceptsBoundaryValues | Valeurs aux limites acceptées |
| TestValidationErrorListsAllProblems | Tous les problèmes signalés ensemble |
| TestMarshalParseRoundTrip | Aller-retour sans perte |
| TestHistoryTTLDuration, TestReceiveDirOrDefault | Conversions |

## Limites connues

- Ce module valide les paramètres ; c'est le code appelant qui les applique (port, durée de l'historique, etc.).
- start_in_tray signifie « démarrer réduit dans la zone de notification ». Le lancement automatique avec Windows n'est pas implémenté.
- Les paramètres propres à Android (modes d'énergie) ne sont pas ici.