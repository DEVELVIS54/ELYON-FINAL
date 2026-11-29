# Module history (Go)

Chemin : elyon-desktop/internal/history/

Statut : validé, 16 tests passent (go test ./internal/history/ -v).

## Rôle

Historique du presse-papiers, uniquement en mémoire vive : rien n'est jamais écrit sur disque. Chaque élément est écrasé par des zéros (0x00) dès qu'il quitte l'historique. Dépend uniquement de internal/crypto (fonction Zeroize).

## Fichiers

| Fichier | Contenu |
|---|---|
| history.go | History, Config, Item, Entry, types Kind et Origin, erreurs |
| history_test.go | Tests unitaires |

## Limites par défaut (DefaultConfig)

| Paramètre | Valeur |
|---|---|
| MaxItems | 10 éléments |
| MaxItemBytes | 1 Mio par élément |
| MaxTotalBytes | 5 Mio au total |
| TTL | 1 heure (15 minutes, 1 heure, ou 0 pour aucune expiration automatique) |

Les images volumineuses ne sont pas conservées : au-delà de 1 Mio, Add renvoie ErrItemTooLarge.

## API

| Fonction | Rôle |
|---|---|
| New(cfg) | Crée un historique |
| Add(item) | Ajoute un élément (copie des données), évince et efface les plus anciens si besoin |
| List() | Métadonnées, du plus récent au plus ancien, sans le contenu |
| Get(id) | Copie d'un élément (l'appelant efface sa copie avec crypto.Zeroize) |
| Remove(id) | Supprime et efface un élément |
| Clear() | Purge manuelle de tout l'historique |
| SetTTL(d) | Change la durée de vie, efface immédiatement ce qui est déjà expiré |
| PurgeExpired() | Efface les éléments expirés, renvoie leur nombre |
| Len(), Size() | Nombre d'éléments, total d'octets |
| Close() | Efface tout et arrête le minuteur |

## Utilisation

    h := history.New(history.DefaultConfig())
    defer h.Close()

    h.Add(history.Item{
        ID: itemID, Kind: history.KindText, Origin: history.OriginRemote,
        SenderID: deviceID, Data: texte, TimestampMs: ts,
    })

    for _, e := range h.List() { /* afficher e.ID, e.Size, e.ExpiresAt */ }

    it, _ := h.Get(id)
    // ... utiliser it.Data ...
    crypto.Zeroize(it.Data)

## Décisions de conception

- Expiration évènementielle : un seul minuteur, programmé sur la prochaine expiration. Aucun polling, et aucune activité quand l'historique est vide. Les accès (Add, List, Get, Len) purgent aussi les éléments expirés.
- Effacement systématique : expiration, éviction, suppression, purge et fermeture écrasent le contenu par des zéros (et l'empreinte SHA-256 utilisée pour les doublons).
- Copies à l'entrée et à la sortie : l'historique ne partage jamais ses tampons avec l'appelant.
- Pas de doublons : un élément de même identifiant, ou de même contenu et même type, remplace l'ancien au lieu d'être ajouté.
- List ne renvoie pas le contenu : moins de copies de données sensibles en mémoire.
- Aucun journal : le module n'écrit rien, conformément à la charte No-PII.

## Tests

| Test | Vérifie |
|---|---|
| TestDefaultConfig | Valeurs par défaut et normalisation |
| TestAddListOrder | Ordre, métadonnées, date d'expiration, tailles |
| TestMaxItemsEvictsOldestAndZeroes | Limite de 10 éléments, éviction et effacement du plus ancien |
| TestMaxTotalBytesEviction | Limite de taille totale |
| TestRejectsInvalidItems | Identifiant, type, origine, vide, trop gros |
| TestItemLargerThanTotalRejected | Un ajout refusé n'évince rien |
| TestCopySemantics | Copies à l'entrée et à la sortie |
| TestDuplicateContentAndIDReplaced | Remplacement des doublons |
| TestRemoveAndClearZero | Suppression, purge et effacement |
| TestLazyExpiryAndZeroing | Expiration exacte à 1 heure et effacement |
| TestSetTTL | Changement de durée de vie |
| TestPurgeExpired | Purge des éléments expirés |
| TestTimerExpiresWithoutAnyAccess | Le minuteur efface seul, sans aucun accès |
| TestTimerReschedulesForRemainingItems | Le minuteur se reprogramme pour les éléments restants |
| TestCloseClearsAndRejects | Fermeture, ajouts refusés, minuteur arrêté |
| TestConcurrentUse | Accès concurrents (8 goroutines) |

## Limites connues

- Go ne garantit pas l'absence de copies antérieures en mémoire (pile, ramasse-miettes) : l'effacement porte sur le tampon stocké, pas sur d'éventuelles copies temporaires.
- Windows peut écrire des pages mémoire dans son fichier d'échange (pagefile) : « uniquement en RAM » signifie ici « jamais écrit par Elyon sur disque ». Un verrouillage de la mémoire (VirtualLock) pourra être étudié plus tard.
- Les copies renvoyées par Get sont à la charge de l'appelant.