# Architecture d'Elyon

## Objectif

Un presse-papiers unifié et un transfert de fichiers entre PC et Android, avec trois exigences : latence imperceptible, faible consommation (batterie, RAM, espace disque) et confidentialité totale (aucun serveur, aucune télémétrie).

## Structure du dépôt

- docs : documentation (testvectors contient les vecteurs de test partagés Go et Kotlin)
- elyon-desktop : application Windows 11 en Go (cmd/elyon pour le point d'entrée et le System Tray, internal pour crypto, protocol, pairing, store, clipboard, net, transfer, history, tray, config, perf)
- elyon-mobile : application Android (android pour le coeur en Kotlin natif, lib pour l'interface Flutter uniquement)
- spikes : essais jetables de validation technique

## Architecture en couches

Chaque couche ne dépend que de celles situées en dessous.

| Couche | PC (Go) | Android (Kotlin) |
|---|---|---|
| Points d'entrée | presse-papiers, tray | tuile, partage, notifications |
| Logique métier | history, transfer | history, transfer |
| Protocole et crypto | protocol, crypto | protocol, crypto (identiques) |
| Réseau | net (TCP persistant) | net (TCP persistant) |
| Secrets | store (DPAPI) | Keystore |

## Principes

1. crypto et protocol ne dépendent d'aucun autre module : ce sont les briques les plus testées.
2. Les points d'entrée ne parlent jamais directement au réseau.
3. Aucun polling : tout est piloté par des événements.
4. Les secrets ne sont jamais écrits en clair sur disque ni dans les journaux.
5. Go et Kotlin sont vérifiés contre les mêmes vecteurs de test (docs/testvectors).

## Sécurité en bref

- Chiffrement AES-256-GCM, tag de 128 bits, nonce de 96 bits.
- Une clé par direction, dérivée de K_master par HKDF-SHA256 avec un sel de session.
- Protection anti-rejeu par compteur monotone et fenêtre de temps (voir le module protocol).
- Secrets stockés via Windows DPAPI (PC) et Android Keystore (mobile).