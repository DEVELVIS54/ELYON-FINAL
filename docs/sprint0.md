# Sprint 0 — Validations Android (sur émulateur)

Date : 7 décembre 2026. Le téléphone n'étant pas disponible, le Sprint 0 a été mené sur l'émulateur Android (Android 15, API 35, x86_64, accélération WHPX), relié au PC par le réseau de l'émulateur (le PC est vu à l'adresse 10.0.2.2). Ce qui dépend du matériel réel est listé à la fin : à refaire sur le téléphone.

## Outils (dossier spikes/, essais jetables)

| Outil | Rôle |
|---|---|
| spikes/clipboard-tile-android | Application d'essai en Kotlin pur, sans aucune bibliothèque (ni AppCompat, ni Google Play Services) : tuile des Réglages rapides, activité transparente de lecture, menu Partager et action sur texte sélectionné, service de premier plan (TCP persistant, keepalive), notification « Copié depuis PC — Appuyer pour copier », mesure de latence. AGP 8.11.1, Kotlin 2.2.20, Gradle 8.14 (comme le modèle Flutter 3.41). |
| spikes/tcp-echo-go | Banc de mesure côté PC : renvoie les PING, reçoit les copies, pousse des textes vers le téléphone (`push`), journal horodaté. Trames en clair : ce n'est pas le protocole Elyon. |

Construire et lancer :

```
cd spikes/tcp-echo-go && go run . serve -addr 127.0.0.1:41235 -log sprint0.log
cd spikes/clipboard-tile-android && gradlew assembleDebug
adb install -r app/build/outputs/apk/debug/app-debug.apk
adb shell am start -n com.elyon.spike/.MainActivity --ez autostart true --es host 10.0.2.2 --ei port 41235
adb shell cmd statusbar add-tile com.elyon.spike/.ClipboardTileService
```

Sur un vrai téléphone, remplacer 10.0.2.2 par l'adresse du PC et faire écouter le banc sur `:41235` (après `scripts\firewall.ps1 -Port 41235` ou une règle équivalente).

## Résultats

| Question du Sprint 0 | Résultat sur émulateur |
|---|---|
| Lecture du presse-papiers en arrière-plan (Android 10+) | **Refusée**, comme prévu : « Denying clipboard access to com.elyon.spike, application is not in focus » (lecture lancée depuis le service, application en arrière-plan). |
| Tuile des Réglages rapides (flux 2, Android → PC) | **Validé** sur Android 15 avec `startActivityAndCollapse(PendingIntent)` : appui, activité transparente, lecture dans `onWindowFocusChanged`, envoi au PC. **525 ms** de l'appui à la lecture (ouverture de l'activité et fermeture du volet), envoi immédiat ensuite ; le PC a reçu le texte. |
| Contenus sensibles | Le filtre `ClipDescription.EXTRA_IS_SENSITIVE` est en place dans l'activité de lecture ; non exercé (aucune application de mots de passe sur l'émulateur). |
| Notification du PC (flux 4, PC → Android) | **Validé** : texte poussé par le PC, notification « Copié depuis PC — Appuyer pour copier » (contenu masqué sur écran verrouillé), appui → texte écrit dans le presse-papiers Android **depuis l'arrière-plan** (récepteur, sans ouvrir d'activité). |
| Latence aller-retour, 1 Ko | Application chauffée, 2 × 500 envois, 0 perte : **p50 2,0–2,1 ms, p95 4,4–4,7 ms, p99 6,6–7,4 ms**. Première série (à froid) : p50 3,95 ms, p95 9,88 ms, max 1,3 s (premier envoi). Cible du cahier : p95 < 50 ms. |
| Service de premier plan sous Doze | Doze profond forcé (écran éteint, chargeur « débranché », `deviceidle force-idle`) pendant 3 min : keepalive toutes les **30,0 s exactement**, les 3 textes poussés par le PC sont arrivés **immédiatement** (`Doze=true`). Même résultat avec l'application placée dans le compartiment **« restreint »** en plus de Doze. Un service de premier plan échappe donc aux coupures réseau de Doze. |
| Connexion et reconnexion | Connexion en 9 à 90 ms ; reconnexion automatique après une coupure du réseau de l'émulateur au démarrage. |
| Taille de l'APK d'essai (debug, x86_64) | 2,5 Mo, sans bibliothèque. |
| Mémoire du service (debug, émulateur) | PSS 39 à 45 Mo, application en arrière-plan. Au-dessus de la cible (15 à 30 Mo) ; chiffre indicatif (version de débogage, ART de l'émulateur), à mesurer en version release sur le téléphone. |

## Constats à reporter dans l'application

1. **Type de service de premier plan.** Android 14+ impose un type. `dataSync` est limité à 6 h par jour sur Android 15 : inadapté à une connexion permanente. L'essai utilise `specialUse` (avec la justification `PROPERTY_SPECIAL_USE_FGS_SUBTYPE`), acceptable hors Google Play ; pour une publication sur le Play Store, la justification devra être soumise et acceptée.
2. **Connexions mortes côté PC.** Après la réinstallation de l'application, le banc a gardé une connexion morte (« envoyé à 2 téléphones ») : le serveur Elyon doit couper une connexion sans trame reçue pendant plus de deux intervalles de keepalive. Le module net prévoit PING ; vérifier ce délai côté PC.
3. **Minuteur de keepalive unique.** Un défaut de l'essai (deux minuteurs après une reconnexion) a été corrigé : dans l'application, le keepalive doit être annulé et reprogrammé à chaque connexion.
4. **Réseau au démarrage.** Juste après le démarrage, le réseau peut être absent puis revenir : la reconnexion doit réessayer avec un délai croissant, et le `NetworkCallback` prévu par le cahier des charges devrait déclencher une reconnexion immédiate quand le Wi-Fi revient.
5. **Délai de la tuile.** Environ 0,5 s entre l'appui et la lecture, dû à l'ouverture de l'activité transparente : acceptable pour un geste volontaire, à mesurer sur le téléphone.

## À refaire sur le vrai téléphone

- **Endormissement du processeur** : le processeur de l'émulateur ne s'endort jamais (il tourne sur celui du PC). Sur un téléphone, écran éteint et sans wakelock, les minuteurs du keepalive peuvent glisser : mesurer les écarts entre keepalive dans le journal du PC pendant au moins 30 minutes, écran éteint, sur batterie.
- **Gestionnaires de batterie des constructeurs** (Samsung, Xiaomi, Huawei…) : ils peuvent arrêter un service de premier plan ; tester avec et sans exemption d'optimisation de la batterie.
- **Latence Wi-Fi réelle** (cible p95 < 50 ms) et en point d'accès (cible p95 < 100 ms) : l'émulateur passe par la boucle locale du PC, ses chiffres sont un minimum théorique.
- **Consommation** sur 8 h (`dumpsys batterystats`) et **mémoire en version release**.
- Tuile, partage et notification sur la version d'Android du téléphone (si elle est inférieure à 14, l'ancienne forme de `startActivityAndCollapse` est utilisée).
