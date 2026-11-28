# Module protocol (Go)

Chemin : elyon-desktop/internal/protocol/

Statut : validé, 16 tests passent (go test ./internal/protocol/ -v).

## Rôle

Définit le format binaire des trames, le chiffrement et le déchiffrement des messages, et la protection anti-rejeu. Il dépend uniquement de internal/crypto. La spécification complète est dans docs/protocol.md.

## Fichiers

| Fichier | Contenu |
|---|---|
| frame.go | Constantes, types de trames, erreurs, Header, ParseHeader, ReadFrame |
| aad.go | Header.AAD : encodage de l'en-tête (24 octets), utilisé comme AAD |
| replay.go | ReplayGuard : fenêtre d'horodatage, session, ordre des seq |
| session.go | Sender (Seal, Send), Receiver (Open, Receive), Message |
| protocol_test.go | Tests unitaires |
| vectors_test.go | Test des vecteurs partagés avec Android |

## Utilisation

    // Chaque sens a sa propre clé (voir le module crypto).
    sender, _ := protocol.NewSender(keys.PCToAndroid)
    receiver, _ := protocol.NewReceiver(keys.AndroidToPC)

    // Envoi : chiffre et écrit sous verrou, l'ordre des seq est garanti.
    err := sender.Send(conn, protocol.TypeClipText, []byte("texte"))

    // Réception : lit une trame sur le flux, la vérifie, la déchiffre.
    msg, err := receiver.Receive(conn)
    if err != nil {
        conn.Close() // toute erreur coupe la connexion
    }

## Décisions de conception

- seq égal au compteur du nonce : le récepteur vérifie cette égalité, ce qui lie l'ordre applicatif au nonce.
- En-tête entièrement authentifié (AAD) : le type, seq, l'horodatage et la longueur ne peuvent pas être modifiés.
- Authentification avant anti-rejeu : une trame forgée ne peut pas faire avancer l'état du récepteur.
- seq strictement croissant : TCP conserve l'ordre, donc toute trame rejouée ou hors ordre est refusée.
- Taille vérifiée avant allocation : ReadFrame refuse une longueur annoncée excessive sans réserver de mémoire (borne de 2 Mio par message).
- Send sous verrou : plusieurs goroutines peuvent envoyer sans casser l'ordre des seq.
- Horloge injectable : les tests contrôlent le temps, sans attente réelle.

## Tests

| Test | Vérifie |
|---|---|
| TestRoundTripAllTypesAndSizes | Aller-retour de tous les types, de 0 octet à 2 Mio |
| TestHeaderLayout | Disposition exacte des octets de l'en-tête |
| TestParseHeaderErrors | Magic, version, type inconnu, en-tête court |
| TestTamperEveryBit | Chaque bit de la trame, modifié un par un, est rejeté sans perturber l'état |
| TestShortAndInconsistentFrames | Trames trop courtes, tronquées ou trop longues |
| TestReplayRejected | Rejeu et trames hors ordre |
| TestTimestampWindow | Limites exactes de la fenêtre de 30 s, passé et futur |
| TestStaleFrameDoesNotAdvanceState | Une trame périmée n'altère pas l'état |
| TestWrongKeyAndReflection | Mauvaise clé, ou clé de l'autre sens, rejetée |
| TestSessionMismatch | Changement de préfixe de session détecté |
| TestSealRejectsInvalidInput | Type inconnu et message trop grand, sans consommer de compteur |
| TestReadFrameStream | Lecture de plusieurs trames sur un flux |
| TestReadFrameTruncated | Flux coupé en plein milieu |
| TestReadFrameRejectsBadLengthBeforeAllocating | Longueurs aberrantes refusées |
| TestConcurrentSendKeepsOrder | 400 envois concurrents, tous acceptés dans l'ordre |
| TestFrameVectors | Trames identiques aux vecteurs partagés avec Android |

## Limites connues

- La fenêtre de ± 30 s suppose des horloges synchronisées (voir docs/protocol.md).
- Le format du contenu de chaque type de trame est défini plus tard (modules clipboard et transfer).
- Aucune compression à ce niveau : elle sera appliquée par la couche supérieure, avant le chiffrement.