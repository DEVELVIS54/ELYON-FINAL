# Application Android (Kotlin natif + interface Flutter)

Chemin : elyon-mobile/ (Kotlin dans android/app/src/main/kotlin/com/elyon/, interface dans lib/).

Statut : implémenté et validé de bout en bout sur émulateur (Android 15, API 35) avec le vrai elyon.exe. 21 tests Kotlin (dont tous les vecteurs partagés avec le Go et les 49 cas de l'assainisseur HTML), 6 tests Flutter. À valider sur un téléphone réel : voir « Limites ».

## Architecture (cahier des charges, section 8)

```
── processus « :ui » (libéré 1 min après que l'interface a quitté l'écran) ──
Flutter (lib/)            interface seulement : 3 onglets, aucun réseau ni cryptographie
   │  canal « elyon/core » (actions) et « elyon/state » (état poussé)
MainActivity.kt           pont ; lit le presse-papiers et ouvre les fichiers choisis
entry/ScanActivity.kt     scan du QR code (CameraX)
ipc/CoreClient.kt         liaison au cœur (Messenger), actions en file
   │  ipc/CoreIpc.kt : valeurs en JSON, fichier en descripteur ouvert
── processus principal (jamais de Flutter) ──
service/CoreBridgeService.kt  service de liaison non exporté, état regroupé toutes les 50 ms
service/ElyonCore.kt      cœur unique de l'application : appairage, connexion,
                          presse-papiers, historique, fichiers, modes d'énergie
service/ElyonService.kt   service de premier plan « specialUse » (garde la connexion)
entry/                    tuile, lecture transparente, partage, actions de notification, démarrage
core/                     crypto, protocol, pairing, clip, net, history, transfer (portables, testés sur JVM)
```

Dépendances : SDK Android, Kotlin, CameraX et ZXing (scan du QR code uniquement). Aucune dépendance à Google Play Services, Firebase ou à un outil d'analyse.

## Correspondance avec le PC (mêmes octets)

| Module Kotlin | Référence Go | Vérifié par |
|---|---|---|
| core/crypto (AesGcm, Hkdf, SessionKeys, NonceGenerator) | internal/crypto | aes-gcm-vectors.json, net-handshake-vectors.json |
| core/protocol (Frame, Sender, Receiver, ReplayGuard) | internal/protocol | frame-vectors.json, rejeu, altération, fenêtre de 30 s |
| core/pairing (PairingUri) | internal/pairing/offer.go | pairing-uri-vectors.json (3 valides, 21 invalides) |
| core/clip (ClipPayload, HtmlSanitizer) | internal/clipboard | clip-payload-vectors.json ; 49 cas générés depuis sanitize_test.go |
| core/net (Handshake, PeerConnection, Reconnector, Discovery) | internal/net | net-handshake-vectors.json ; faux PC (appairage, reprise, refus) |
| core/transfer (TransferFrames, TransferManager) | internal/transfer | transfer-vectors.json ; transferts dos à dos |
| core/history (History) | internal/history | limites, dédoublonnage, effacement, expiration |

## Fonctionnement

- **Appairage** : scan du QR code (CameraX + ZXing), import d'une image, ou collage du lien `elyon://pair…`. Lecture stricte de l'URI, poignée de main PAIR, K_master rangée dans le coffre (clé AES-256 Android Keystore non exportable, nom du secret en données authentifiées), exclue des sauvegardes.
- **Connexion** : une connexion TCP persistante, PING si rien n'est parti depuis 15 s (30 s en mode Économe, sous les 45 s d'inactivité tolérées par le PC), reconnexion par dernière adresse puis mDNS (NsdManager, `MulticastLock` le temps de la recherche), attente croissante de 1 à 30 s, relance immédiate sur changement de réseau (`NetworkCallback`) et au retour au premier plan, reprise au démarrage du téléphone.
- **Flux 2/3 (Android → PC)** : tuile des Réglages rapides (activité transparente qui lit le presse-papiers au focus), menu Partager et action sur texte sélectionné, bouton de l'application. Contenus `EXTRA_IS_SENSITIVE` jamais lus. Texte enrichi assaini avant envoi.
- **Flux 4 (PC → Android)** : notification « Copié depuis PC — Appuyer pour copier » (contenu masqué sur l'écran verrouillé) ; l'appui écrit le texte (et le HTML réassaini) dans le presse-papiers. Anti-écho de 400 ms.
- **Historique** : RAM uniquement, 10 éléments, 1 Mio par élément, 5 Mio au total, durée de vie 15 min / 1 h / fermeture, effacement par des zéros, un seul minuteur.
- **Fichiers** : envoi par Partager ou par le sélecteur ; réception dans Téléchargements/Elyon (MediaStore, fichier en attente jusqu'à la vérification SHA-256, supprimé en cas d'échec) ; confirmation au-delà du seuil (10 Mo par défaut) par notification ou dans l'application.
- **Modes d'énergie** : Actif (écran allumé ou en charge) et Économe (écran éteint sur batterie), bascule automatique.

## Essais de bout en bout (émulateur ↔ elyon.exe, 8 décembre 2026)

| Essai | Résultat |
|---|---|
| Appairage réel (QR du PC décodé, lien saisi dans l'application) | Réussi : « connecte (appairage : true) » côté PC, clé en Keystore |
| Reconnexion après mise à jour de l'application | Une seule reconnexion RESUME, en 1 s |
| Reconnexion après redémarrage d'elyon.exe | En 1 s |
| PC → Android (texte) | Notification affichée ; appui : texte copié |
| PC → Android (HTML avec `<script>` et pixel espion) | Reçu `<p><b>Gras</b> et <i>italique</i></p>` : script et image retirés |
| Android → PC (Partager) | Texte dans le presse-papiers Windows, origine « phone » dans l'historique du PC |
| Android → PC (tuile) | Texte reçu par le PC |
| Fichier Android → PC (3 Mo, sélecteur système) | Reçu dans Downloads\Elyon, taille et SHA-256 identiques |
| Version release (R8, obfuscation) | Démarre et se reconnecte |
| Interface dans son processus (« :ui ») | État reçu du cœur ; copie PC → Android, « Copier et envoyer » Android → PC, fichier de 2 Mo (descripteur passé entre processus) : SHA-256 identique |
| Mémoire, interface fermée | Processus « :ui » terminé 1 min après la sortie ; service seul : **16,2 Mo PSS** (cible 15 à 30 Mo, contre 66 Mo avant la séparation) ; il reçoit toujours les copies du PC |
| Icône et écran de démarrage | Logo d'elyon.exe dans le tiroir d'applications et au lancement |

Défauts trouvés et corrigés pendant ces essais : course entre l'appairage et le démarrage du service (connexions en double), boucle de démarrage du service qui faisait rejeter les notifications par Android (« enqueue rate »), autorisation temporaire d'un fichier partagé perdue avant la lecture.

## Logo

Même trace que l'icône d'elyon.exe (cmd/mkicon) : icône adaptative vectorielle (res/drawable/ic_launcher_foreground.xml, fond blanc, version monochrome pour les icônes à thème), icône des notifications et de la tuile (ic_elyon), écran de démarrage. Les PNG (mipmap-*/ic_launcher.png, assets/icons/elyon.png) sont produits par :

```
cd elyon-desktop && go run ./cmd/mkicon -android ../elyon-mobile
```

## Construction

```
cd elyon-mobile
flutter analyze && flutter test
cd android && gradlew :app:testDebugUnitTest      (tests Kotlin, vecteurs partagés)
cd .. && flutter build apk --release --split-per-abi --obfuscate --split-debug-info=build/symbols
```

APK release : arm64 8,3 Mo, armeabi-v7a 7,7 Mo, x86_64 8,4 Mo (bibliothèques natives compressées). Signature : clé de débogage pour l'instant ; une clé personnelle est à créer et à sauvegarder avant toute diffusion (Sprint 4).

## Limites connues

- **Mémoire** : le moteur Flutter (environ 50 Mo) ne vit que dans le processus « :ui ». Une minute après que l'interface a quitté l'écran, ce processus se termine ; Android recrée l'activité à l'identique au retour (démarrage à froid de Flutter, moins d'une seconde). Le délai ne s'applique pas pendant un scan ou un choix de fichier.
- **À valider sur un téléphone réel** (voir docs/sprint0.md) : sommeil du processeur écran éteint, gestionnaires de batterie des constructeurs, latence Wi-Fi et point d'accès, consommation sur 8 h, caméra réelle pour le scan, réception d'un fichier envoyé par le PC (le sélecteur de fichier du PC n'a pas pu être automatisé ; le même code est couvert par les tests de transfert dans les deux sens).
- Un seul PC appairé à la fois.
- Images : seules les copies texte et texte enrichi sont synchronisées ; les images passent par l'envoi de fichier.
