// Package ui expose au processus de la fenetre Elyon (elyon_ui.exe, Flutter)
// une API de controle locale : JSON sur HTTP, en boucle locale uniquement,
// protegee par un jeton aleatoire transmis au lancement de la fenetre.
//
// La fenetre ne contient ni reseau P2P ni cryptographie : elle affiche l'etat
// du service et lui transmet les actions de l'utilisateur. Les mises a jour
// sont poussees par une requete d'attente (long polling sur /v1/events) : la
// fenetre ne fait aucun polling periodique.
package ui

import (
	"errors"
	"sync"
	"time"

	"elyon/internal/config"
)

// Version de l'API (prefixe des chemins).
const APIVersion = "v1"

// ErrNotFound : element ou telephone inconnu.
var ErrNotFound = errors.New("ui: introuvable")

// PreviewRunes est la longueur maximale de l'apercu d'un element.
const PreviewRunes = 280

// UserError est une erreur dont le message peut etre montre tel quel.
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

// State est l'etat general affiche par la fenetre.
type State struct {
	Version     string   `json:"version"`
	DeviceID    string   `json:"device_id"` // UUID du PC
	Port        int      `json:"port"`
	Addresses   []string `json:"addresses"` // adresses IPv4 privees du PC
	Paused      bool     `json:"paused"`
	Pairing     bool     `json:"pairing"`
	Peers       []Peer   `json:"peers"`
	Connected   int      `json:"connected"`
	HistoryTTL  string   `json:"history_ttl"`
	HistoryMax  int      `json:"history_max"`
	ReceiveDir  string   `json:"receive_dir"`
	RichText    bool     `json:"rich_text"`
	Direction   string   `json:"direction"`
	StartedAtMs int64    `json:"started_at_ms"`
}

// Peer est un telephone appaire.
type Peer struct {
	ID        string `json:"id"`
	Connected bool   `json:"connected"`
	Address   string `json:"address,omitempty"`
}

// HistoryItem decrit un element de l'historique avec un apercu du texte.
type HistoryItem struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`   // text, rich, image
	Origin      string `json:"origin"` // pc, phone
	Sender      string `json:"sender,omitempty"`
	Size        int    `json:"size"`
	TimestampMs int64  `json:"timestamp_ms"`
	ExpiresAtMs int64  `json:"expires_at_ms,omitempty"` // 0 : pas d'expiration
	Preview     string `json:"preview"`
	Truncated   bool   `json:"truncated"`
}

// Pairing est la session d'appairage en cours.
type Pairing struct {
	Active      bool   `json:"active"`
	Size        int    `json:"size"`    // modules par cote
	Modules     string `json:"modules"` // Size*Size caracteres '1' (noir) ou '0', ligne par ligne
	ExpiresAtMs int64  `json:"expires_at_ms"`
}

// SaveResult accompagne l'enregistrement des parametres.
type SaveResult struct {
	RestartRequired bool `json:"restart_required"`
}

// Backend est ce que le service met a disposition de la fenetre. Toutes les
// methodes peuvent etre appelees depuis plusieurs goroutines.
type Backend interface {
	State() State
	History() []HistoryItem
	UseHistory(id string) error
	DeleteHistory(id string) error
	ClearHistory()
	SetPaused(paused bool)
	StartPairing() (Pairing, error)
	CurrentPairing() Pairing
	CancelPairing()
	Settings() config.Settings
	SaveSettings(s config.Settings) (SaveResult, error)
	// SendFile ouvre le selecteur de fichier du PC et envoie le fichier choisi.
	SendFile() error
	// Unpair oublie un telephone ("" : tous).
	Unpair(id string) error
	Quit()
}

// Hub signale les changements a la fenetre : chaque Changed incremente un
// numero de version et reveille les requetes en attente.
type Hub struct {
	mu      sync.Mutex
	version uint64
	wake    chan struct{}
}

// NewHub cree un Hub.
func NewHub() *Hub { return &Hub{version: 1, wake: make(chan struct{})} }

// Changed signale un changement d'etat.
func (h *Hub) Changed() {
	h.mu.Lock()
	h.version++
	close(h.wake)
	h.wake = make(chan struct{})
	h.mu.Unlock()
}

// Version renvoie le numero de version courant.
func (h *Hub) Version() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.version
}

// Wait attend que la version depasse since, au plus max, ou que done se ferme.
// Renvoie la version courante.
func (h *Hub) Wait(since uint64, max time.Duration, done <-chan struct{}) uint64 {
	h.mu.Lock()
	v, wake := h.version, h.wake
	h.mu.Unlock()
	if v > since {
		return v
	}
	t := time.NewTimer(max)
	defer t.Stop()
	select {
	case <-wake:
	case <-t.C:
	case <-done:
	}
	return h.Version()
}
