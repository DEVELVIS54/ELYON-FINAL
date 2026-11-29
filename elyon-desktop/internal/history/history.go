// Package history gere l'historique du presse-papiers d'Elyon, uniquement en
// memoire vive : jamais ecrit sur disque. Chaque element est efface par des
// zeros (0x00) des qu'il sort de l'historique (expiration, eviction,
// suppression, purge ou fermeture).
//
// Limites par defaut : 10 elements, 1 Mio par element, 5 Mio au total,
// expiration au bout d'une heure.
package history

import (
    "crypto/sha256"
    "errors"
    "sync"
    "time"

    "elyon/internal/crypto"
)

const (
    DefaultMaxItems      = 10
    DefaultMaxItemBytes  = 1 << 20 // 1 Mio
    DefaultMaxTotalBytes = 5 << 20 // 5 Mio

    TTL15Minutes = 15 * time.Minute
    TTL1Hour     = time.Hour
    // TTLNone : pas d'expiration automatique (fermeture ou purge manuelle).
    TTLNone time.Duration = 0
)

var (
    ErrInvalidID     = errors.New("history: identifiant vide")
    ErrInvalidKind   = errors.New("history: type d'element invalide")
    ErrInvalidOrigin = errors.New("history: origine invalide")
    ErrEmptyItem     = errors.New("history: element vide")
    ErrItemTooLarge  = errors.New("history: element trop volumineux")
    ErrNotFound      = errors.New("history: element introuvable")
    ErrClosed        = errors.New("history: historique ferme")
)

// Kind est la nature d'un element.
type Kind uint8

const (
    KindText     Kind = 1
    KindRichText Kind = 2
    KindImage    Kind = 3
)

// Valid indique si le type est connu.
func (k Kind) Valid() bool { return k >= KindText && k <= KindImage }

// Origin indique d'ou vient l'element.
type Origin uint8

const (
    OriginLocal  Origin = 1
    OriginRemote Origin = 2
)

// Valid indique si l'origine est connue.
func (o Origin) Valid() bool { return o == OriginLocal || o == OriginRemote }

// Config regroupe les limites de l'historique. Les valeurs nulles ou
// negatives de taille sont remplacees par les valeurs par defaut.
type Config struct {
    MaxItems      int
    MaxItemBytes  int
    MaxTotalBytes int
    TTL           time.Duration // 0 = pas d'expiration automatique
}

// DefaultConfig renvoie la configuration du cahier des charges.
func DefaultConfig() Config {
    return Config{
        MaxItems:      DefaultMaxItems,
        MaxItemBytes:  DefaultMaxItemBytes,
        MaxTotalBytes: DefaultMaxTotalBytes,
        TTL:           TTL1Hour,
    }
}

// Item est un element a ajouter ou a lire (Data est toujours une copie).
type Item struct {
    ID          string // item_id (UUID) fourni par l'appelant
    Kind        Kind
    Origin      Origin
    SenderID    string
    Data        []byte
    TimestampMs int64
}

// Entry decrit un element sans son contenu (pour l'affichage).
type Entry struct {
    ID          string
    Kind        Kind
    Origin      Origin
    SenderID    string
    Size        int
    TimestampMs int64
    AddedAt     time.Time
    ExpiresAt   time.Time // zero si pas d'expiration
}

type entry struct {
    id          string
    kind        Kind
    origin      Origin
    senderID    string
    data        []byte
    hash        [32]byte
    timestampMs int64
    addedAt     time.Time
}

// History est un historique borne, en memoire, avec expiration evenementielle
// (un seul minuteur, programme sur la prochaine expiration, aucun polling).
type History struct {
    mu     sync.Mutex
    cfg    Config
    now    func() time.Time
    items  []*entry // du plus recent au plus ancien
    total  int
    timer  *time.Timer
    closed bool
}

// New cree un historique avec l'horloge systeme.
func New(cfg Config) *History { return newWithClock(cfg, nil) }

func newWithClock(cfg Config, now func() time.Time) *History {
    if cfg.MaxItems <= 0 {
        cfg.MaxItems = DefaultMaxItems
    }
    if cfg.MaxItemBytes <= 0 {
        cfg.MaxItemBytes = DefaultMaxItemBytes
    }
    if cfg.MaxTotalBytes <= 0 {
        cfg.MaxTotalBytes = DefaultMaxTotalBytes
    }
    if cfg.TTL < 0 {
        cfg.TTL = 0
    }
    if now == nil {
        now = time.Now
    }
    return &History{cfg: cfg, now: now}
}

// Add ajoute un element (le contenu est copie). Un element de meme
// identifiant ou de meme contenu est remplace, pas duplique. Les plus
// anciens elements sont evinces (et effaces) si une limite est depassee.
func (h *History) Add(it Item) error {
    if it.ID == "" {
        return ErrInvalidID
    }
    if !it.Kind.Valid() {
        return ErrInvalidKind
    }
    if !it.Origin.Valid() {
        return ErrInvalidOrigin
    }
    if len(it.Data) == 0 {
        return ErrEmptyItem
    }
    if len(it.Data) > h.cfg.MaxItemBytes || len(it.Data) > h.cfg.MaxTotalBytes {
        return ErrItemTooLarge
    }

    h.mu.Lock()
    defer h.mu.Unlock()
    if h.closed {
        return ErrClosed
    }
    h.purgeExpiredLocked()

    hash := sha256.Sum256(it.Data)
    for i := 0; i < len(h.items); {
        e := h.items[i]
        if e.id == it.ID || (e.kind == it.Kind && e.hash == hash) {
            h.removeAtLocked(i)
            continue
        }
        i++
    }
    for len(h.items) > 0 &&
        (len(h.items) >= h.cfg.MaxItems || h.total+len(it.Data) > h.cfg.MaxTotalBytes) {
        h.removeAtLocked(len(h.items) - 1)
    }

    data := make([]byte, len(it.Data))
    copy(data, it.Data)
    e := &entry{
        id: it.ID, kind: it.Kind, origin: it.Origin, senderID: it.SenderID,
        data: data, hash: hash, timestampMs: it.TimestampMs, addedAt: h.now(),
    }
    h.items = append([]*entry{e}, h.items...)
    h.total += len(data)
    h.scheduleLocked()
    return nil
}

// List renvoie les elements (sans contenu), du plus recent au plus ancien.
func (h *History) List() []Entry {
    h.mu.Lock()
    defer h.mu.Unlock()
    h.purgeExpiredLocked()
    out := make([]Entry, 0, len(h.items))
    for _, e := range h.items {
        en := Entry{
            ID: e.id, Kind: e.kind, Origin: e.origin, SenderID: e.senderID,
            Size: len(e.data), TimestampMs: e.timestampMs, AddedAt: e.addedAt,
        }
        if h.cfg.TTL > 0 {
            en.ExpiresAt = e.addedAt.Add(h.cfg.TTL)
        }
        out = append(out, en)
    }
    return out
}

// Get renvoie une copie d'un element. L'appelant est responsable d'effacer
// sa copie (crypto.Zeroize) quand il n'en a plus besoin.
func (h *History) Get(id string) (Item, error) {
    h.mu.Lock()
    defer h.mu.Unlock()
    h.purgeExpiredLocked()
    for _, e := range h.items {
        if e.id == id {
            data := make([]byte, len(e.data))
            copy(data, e.data)
            return Item{
                ID: e.id, Kind: e.kind, Origin: e.origin, SenderID: e.senderID,
                Data: data, TimestampMs: e.timestampMs,
            }, nil
        }
    }
    return Item{}, ErrNotFound
}

// Remove supprime et efface un element. Renvoie false s'il n'existe pas.
func (h *History) Remove(id string) bool {
    h.mu.Lock()
    defer h.mu.Unlock()
    for i, e := range h.items {
        if e.id == id {
            h.removeAtLocked(i)
            h.scheduleLocked()
            return true
        }
    }
    return false
}

// Clear efface tous les elements (purge manuelle).
func (h *History) Clear() {
    h.mu.Lock()
    defer h.mu.Unlock()
    h.clearLocked()
}

// Len renvoie le nombre d'elements.
func (h *History) Len() int {
    h.mu.Lock()
    defer h.mu.Unlock()
    h.purgeExpiredLocked()
    return len(h.items)
}

// Size renvoie le total d'octets stockes.
func (h *History) Size() int {
    h.mu.Lock()
    defer h.mu.Unlock()
    h.purgeExpiredLocked()
    return h.total
}

// SetTTL change la duree de vie (0 = pas d'expiration automatique). Les
// elements deja expires selon la nouvelle duree sont effaces immediatement.
func (h *History) SetTTL(ttl time.Duration) {
    h.mu.Lock()
    defer h.mu.Unlock()
    if h.closed {
        return
    }
    if ttl < 0 {
        ttl = 0
    }
    h.cfg.TTL = ttl
    h.purgeExpiredLocked()
    h.scheduleLocked()
}

// PurgeExpired efface les elements expires et renvoie leur nombre.
func (h *History) PurgeExpired() int {
    h.mu.Lock()
    defer h.mu.Unlock()
    n := h.purgeExpiredLocked()
    h.scheduleLocked()
    return n
}

// Close efface tout et arrete le minuteur. Les ajouts suivants echouent.
func (h *History) Close() {
    h.mu.Lock()
    defer h.mu.Unlock()
    h.closed = true
    h.clearLocked()
}

// --- fonctions internes (verrou deja pris) ---

func (h *History) removeAtLocked(i int) {
    e := h.items[i]
    crypto.Zeroize(e.data)
    e.hash = [32]byte{}
    h.total -= len(e.data)
    copy(h.items[i:], h.items[i+1:])
    h.items[len(h.items)-1] = nil
    h.items = h.items[:len(h.items)-1]
}

func (h *History) clearLocked() {
    for len(h.items) > 0 {
        h.removeAtLocked(len(h.items) - 1)
    }
    h.scheduleLocked()
}

func (h *History) purgeExpiredLocked() int {
    if h.cfg.TTL <= 0 {
        return 0
    }
    now := h.now()
    n := 0
    for i := 0; i < len(h.items); {
        if now.Sub(h.items[i].addedAt) >= h.cfg.TTL {
            h.removeAtLocked(i)
            n++
            continue
        }
        i++
    }
    return n
}

// scheduleLocked programme (ou annule) l'unique minuteur sur la prochaine expiration.
func (h *History) scheduleLocked() {
    if h.timer != nil {
        h.timer.Stop()
        h.timer = nil
    }
    if h.closed || h.cfg.TTL <= 0 || len(h.items) == 0 {
        return
    }
    oldest := h.items[0].addedAt
    for _, e := range h.items {
        if e.addedAt.Before(oldest) {
            oldest = e.addedAt
        }
    }
    d := oldest.Add(h.cfg.TTL).Sub(h.now())
    if d < 0 {
        d = 0
    }
    h.timer = time.AfterFunc(d, h.onTimer)
}

func (h *History) onTimer() {
    h.mu.Lock()
    defer h.mu.Unlock()
    if h.closed {
        return
    }
    h.purgeExpiredLocked()
    h.scheduleLocked()
}