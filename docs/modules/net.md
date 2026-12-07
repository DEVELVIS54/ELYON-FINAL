# Module net (Go)

Chemin : elyon-desktop/internal/net/

Statut : implémenté. 35 tests et 1 cible de fuzzing passent dans l'environnement de développement (avec le détecteur de courses, cinq passes de suite). À confirmer sur le PC Windows : `go test ./internal/net/ -v` (35 PASS et 1 SKIP : le test mDNS en UDP, voir plus bas) puis l'échange réel avec le téléphone quand la partie Android existera.

## Rôle

Gère les connexions TCP persistantes entre le PC (serveur) et le téléphone (client) : poignée de main, appairage par PAIR_ACK, dérivation des clés de session, keepalive PING, fermeture par CLOSE, remplacement d'une connexion ancienne, reconnexion (dernière adresse puis mDNS) et annonce mDNS `_elyon._tcp.local`. Le format des trames chiffrées est celui du module protocol (docs/protocol.md) ; ce module ajoute seulement la poignée de main en clair qui les précède.

Le client Go (Dial, Reconnector, Lookup) est la référence du comportement attendu sur Android et sert aux tests ; le PC n'utilise que Server et Responder.

## Fichiers

| Fichier | Contenu |
|---|---|
| net.go | Constantes (délais), erreurs, Timeouts |
| handshake.go | HELLO (36 octets), sel de session, PAIR_ACK, UUID binaire |
| conn.go | Conn : envoi sous verrou, boucle de lecture, PING automatique, CLOSE |
| server.go | Server : écoute, TCP_NODELAY, poignées de main, connexions par téléphone |
| client.go | Dial : connexion côté téléphone (référence pour Android) |
| reconnect.go | Reconnector : dernière adresse, puis mDNS, puis attente croissante |
| dnsmsg.go | Lecture et écriture de messages DNS (PTR, SRV, TXT, A), sans dépendance |
| mdns.go | Responder (annonce du PC) et Lookup (recherche côté téléphone) |

Ajout au module pairing : `Session.SessionKeys(sel)` (fichier keys.go, 2 tests). Elle dérive les clés de session à partir de K_master sans la faire sortir de la session ; elle ne consomme pas le jeton et ne compte pas comme un essai.

## Poignée de main (spécification pour Android)

Avant toute trame chiffrée, chaque appareil envoie un HELLO de 36 octets en clair :

| Offset | Taille | Champ | Description |
|---|---|---|---|
| 0 | 2 | magic | 0x45 0x48 (EH), distinct du magic des trames (EL) |
| 2 | 1 | version | 1 |
| 3 | 1 | code | mode (téléphone vers PC) ou statut (PC vers téléphone) |
| 4 | 16 | uuid | UUID de l'émetteur, en binaire |
| 20 | 16 | demi-sel | 16 octets aléatoires de l'émetteur |

Modes : 0x01 PAIR (premier appairage), 0x02 RESUME (reconnexion). Statuts : 0x00 OK, 0x01 aucun appairage en cours, 0x02 téléphone inconnu, 0x03 PC occupé. Un HELLO de refus porte un demi-sel nul et la connexion est fermée.

Sel de session = demi-sel du téléphone || demi-sel du PC (32 octets). Clés = `DeriveSessionKeys(K_master, sel)`. Chaque appareil apporte sa moitié : ni un appareil ni un attaquant qui rejoue un HELLO ne peut imposer un sel déjà utilisé.

Déroulement, avec un délai total de 10 secondes :

1. Téléphone : HELLO (mode, UUID du téléphone, demi-sel).
2. PC : HELLO (statut, UUID du PC, demi-sel). Le téléphone vérifie d'abord que l'UUID est celui de son PC (sinon ErrPeerMismatch : un autre PC a repris l'adresse), puis le statut.
3. Mode PAIR : le téléphone envoie une trame PAIR_ACK chiffrée (clé du QR code) contenant jeton (16 octets) || UUID du téléphone (16 octets). Le PC la déchiffre, ce qui prouve que le téléphone a lu le QR code, vérifie que l'UUID est celui du HELLO, puis appelle `Session.Pair`. Il répond par un PAIR_ACK chiffré d'un octet : 0x00 accepté, 0x01 jeton incorrect, 0x02 refusé (QR code expiré, annulé, verrouillé ou erreur du coffre). Le jeton ne voyage jamais en clair.
4. Mode RESUME : le téléphone envoie un PING chiffré, le PC répond par un PING. Cet échange confirme que les deux ont la même K_master.

Toute erreur coupe la connexion. Les vecteurs partagés sont dans docs/testvectors/net-handshake-vectors.json (4 HELLO, sel de session, clés dérivées, contenu du PAIR_ACK, identifiant mDNS), produits par un script Python indépendant de l'implémentation Go. L'implémentation Android doit les passer.

## Connexion établie

| Élément | Valeur |
|---|---|
| TCP_NODELAY | Activé des deux côtés (latence minimale pour le presse-papiers) |
| PING | Envoyé si rien n'est parti depuis 15 s (minuteur relancé à chaque envoi, pas de scrutation) |
| Inactivité | Connexion coupée si rien n'est reçu pendant 45 s |
| Écriture | Une trame doit partir en 10 s au plus |
| Poignées de main simultanées | 8 au plus ; au-delà, HELLO « occupé » et fermeture |
| Une connexion par téléphone | Une nouvelle connexion du même téléphone remplace l'ancienne (qui reçoit CLOSE) |
| Fermeture | Close envoie CLOSE (attente d'une seconde au plus) puis ferme |

`Conn.Send` refuse PAIR_ACK, PING et CLOSE, réservés au module. Les messages reçus (texte, fichiers) sont remis au Handler dans l'ordre d'arrivée, dans la goroutine de lecture : il doit rendre la main vite.

## Reconnexion (côté téléphone)

À chaque coupure : dernière adresse connue, puis adresses trouvées par mDNS (sans retenter la même), puis attente de 1 s, 2 s, 4 s… jusqu'à 30 s (± 20 % d'aléa), et ainsi de suite. `Kick()` relance immédiatement (à appeler sur un changement de réseau). Une connexion qui se coupe relance un essai tout de suite. La boucle s'arrête si le PC ne connaît plus le téléphone (ErrUnknownPeer, désappairage).

## mDNS

Le PC annonce :

    _elyon._tcp.local.              PTR  elyon-<id8>._elyon._tcp.local.
    elyon-<id8>._elyon._tcp.local.  SRV  0 0 <port> elyon-<id8>.local.
    elyon-<id8>._elyon._tcp.local.  TXT  "v=1" "id=<id>"
    elyon-<id8>.local.              A    chaque IPv4 privée du PC

`<id>` = 16 premiers caractères hexadécimaux de SHA-256("elyon-mdns-v1:" + UUID du PC en minuscules), `<id8>` ses 8 premiers. L'UUID du PC et le nom de l'ordinateur ne sont pas diffusés. Le téléphone, qui connaît l'UUID, reconnaît son PC par le TXT `id`.

Le répondeur ouvre une socket par interface multicast, annonce deux fois au démarrage, répond aux requêtes PTR, SRV, TXT, A et ANY (et à `_services._dns-sd._udp.local`), répond en unicast aux requêtes « legacy » (port source différent de 5353, TTL de 10 s) et à celles qui le demandent (bit QU), n'envoie pas deux fois la même réponse multicast en moins d'une seconde, et envoie un « au revoir » (TTL 0) à l'arrêt. Le lecteur DNS refuse les pointeurs de compression vers l'avant (aucune boucle possible) et les compteurs incohérents ; il a été soumis à 1,7 million d'entrées aléatoires sans erreur.

## API principale

| Élément | Rôle |
|---|---|
| NewServer(ServerConfig), Serve, ListenAndServe, Close | Serveur du PC |
| ServerConfig.Pairing | Renvoie la session d'appairage en cours (pairing.Session convient) ou nil |
| OnConnect(conn, appairage), OnMessage, OnDisconnect | Événements |
| Server.Conn(uuid), Conns, Broadcast, Disconnect, Port | Connexions établies |
| Conn.Send, Close, Done, Err, PeerUUID | Une connexion |
| Dial(ctx, adresse, DialConfig) | Connexion côté téléphone (Token présent = appairage) |
| Reconnector.Run, Kick, IsPermanent | Reconnexion |
| NewResponder, Start, Close ; Lookup ; MDNSID | mDNS |

## Tests

| Ensemble | Contenu |
|---|---|
| Poignée de main (4) | Disposition exacte du HELLO, refus (taille, magic, version, UUID), PAIR_ACK, vecteurs partagés |
| Serveur et connexion (19) | Appairage puis messages dans les deux sens et reconnexion ; mauvais jeton puis bon jeton ; verrouillage après 3 jetons ; pas de session ou session annulée ; mauvaise K_master sans rien enregistrer ; téléphone inconnu ; autre PC ; PING qui maintient une connexion inactive ; pair silencieux coupé ; HELLO absent ou invalide ; trame altérée ; remplacement d'une connexion ; limite de poignées de main ; types réservés ; 300 envois concurrents dans l'ordre ; message de 2 Mio ; arrêt du serveur ; annulation de Dial ; configuration |
| Reconnexion (4) | Ordre dernière adresse puis mDNS, reconnexion après coupure, arrêt sur erreur permanente, attente croissante plafonnée et Kick |
| mDNS (8 + fuzzing) | Identifiant, réponse PTR complète, requêtes directes, legacy et QU, au revoir, compression et limites, 5 000 mutations, échange réel en UDP |

Le test « échange réel en UDP » ouvre un port UDP : sous Windows, le pare-feu afficherait une alerte à chaque nouveau binaire de test. Il est donc ignoré sous Windows, sauf avec la variable ELYON_TEST_MDNS=1.

## Limites connues

- Pare-feu Windows : au premier lancement d'Elyon, Windows demande d'autoriser l'application ; il faut cocher « Réseaux privés ». Sans cela, le téléphone ne peut pas se connecter.
- mDNS sous Windows : Windows utilise lui-même le port 5353. Le répondeur partage le port (SO_REUSEADDR, réglé par Go) ; cela reste à vérifier sur le PC. Si le démarrage échoue, Elyon doit continuer sans mDNS : la reconnexion par la dernière adresse fonctionne toujours.
- Les sockets mDNS sont ouvertes au démarrage : une interface apparue ensuite (nouveau Wi-Fi) demande de redémarrer le répondeur. Les adresses annoncées, elles, sont recalculées à chaque réponse.
- IPv4 seulement pour l'annonce mDNS (pas d'enregistrement AAAA).
- La fenêtre d'horodatage de ± 30 s du protocole s'applique dès le premier PING : des horloges trop décalées font échouer la poignée de main.
- Le jeton est vérifié après le déchiffrement du PAIR_ACK : un appareil qui n'a pas la K_master du QR code est rejeté sans consommer d'essai. Les 3 essais ne concernent que les jetons erronés chiffrés avec la bonne clé.
