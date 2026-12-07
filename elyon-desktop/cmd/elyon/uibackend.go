package main

import (
	"errors"
	"sort"
	"time"

	"elyon/internal/clipboard"
	"elyon/internal/config"
	"elyon/internal/crypto"
	"elyon/internal/history"
	"elyon/internal/ui"
)

// appVersion est affichee dans la fenetre.
const appVersion = "0.6.0"

// uiDeps relie l'API de la fenetre au reste de l'application. Les fonctions
// nil rendent l'action correspondante indisponible.
type uiDeps struct {
	App        *App
	History    *history.History
	DeviceUUID string
	Port       int
	Started    time.Time
	// Paired renvoie les UUID des telephones appaires.
	Paired func() []string
	// Connected renvoie les telephones connectes (UUID -> adresse).
	Connected func() map[string]string
	// Addresses renvoie les adresses IPv4 privees du PC.
	Addresses func() []string
	// Home renvoie le dossier de l'utilisateur (dossier de reception par defaut).
	Home func() (string, error)
	// SaveSettings enregistre les parametres dans le coffre.
	SaveSettings func(config.Settings) error
	// StartPairing ouvre une session d'appairage (adresse et port du PC).
	StartPairing func() error
	SendFile     func() error
	Unpair       func(id string) error
	Quit         func()
}

type uiBackend struct{ d uiDeps }

var _ ui.Backend = (*uiBackend)(nil)

func (b *uiBackend) State() ui.State {
	s := b.d.App.Settings()
	st := ui.State{
		Version:     appVersion,
		DeviceID:    b.d.DeviceUUID,
		Port:        b.d.Port,
		Addresses:   []string{},
		Paused:      b.d.App.Paused(),
		Pairing:     b.d.App.Pairing(),
		Peers:       []ui.Peer{},
		HistoryTTL:  string(s.Security.HistoryTTL),
		HistoryMax:  history.DefaultMaxItems,
		RichText:    s.Sync.RichText,
		Direction:   string(s.Sync.Direction),
		StartedAtMs: b.d.Started.UnixMilli(),
	}
	if b.d.Addresses != nil {
		st.Addresses = append(st.Addresses, b.d.Addresses()...)
	}
	if b.d.Home != nil {
		if home, err := b.d.Home(); err == nil {
			st.ReceiveDir = s.ReceiveDirOrDefault(home)
		}
	}
	conns := map[string]string{}
	if b.d.Connected != nil {
		conns = b.d.Connected()
	}
	seen := map[string]bool{}
	if b.d.Paired != nil {
		for _, id := range b.d.Paired() {
			addr, ok := conns[id]
			st.Peers = append(st.Peers, ui.Peer{ID: id, Connected: ok, Address: addr})
			seen[id] = true
		}
	}
	// Un telephone connecte pendant l'appairage n'est pas encore dans le coffre.
	for id, addr := range conns {
		if !seen[id] {
			st.Peers = append(st.Peers, ui.Peer{ID: id, Connected: true, Address: addr})
		}
	}
	sort.Slice(st.Peers, func(i, j int) bool {
		if st.Peers[i].Connected != st.Peers[j].Connected {
			return st.Peers[i].Connected
		}
		return st.Peers[i].ID < st.Peers[j].ID
	})
	st.Connected = len(conns)
	return st
}

func (b *uiBackend) History() []ui.HistoryItem {
	if b.d.History == nil {
		return nil
	}
	entries := b.d.History.List()
	out := make([]ui.HistoryItem, 0, len(entries))
	for _, e := range entries {
		it := ui.HistoryItem{
			ID: e.ID, Size: e.Size, TimestampMs: e.TimestampMs,
			Origin: "pc", Kind: "text",
		}
		if e.Origin == history.OriginRemote {
			it.Origin, it.Sender = "phone", e.SenderID
		}
		if !e.ExpiresAt.IsZero() {
			it.ExpiresAtMs = e.ExpiresAt.UnixMilli()
		}
		switch e.Kind {
		case history.KindRichText:
			it.Kind = "rich"
		case history.KindImage:
			it.Kind, it.Preview = "image", "[Image]"
		}
		if e.Kind == history.KindText || e.Kind == history.KindRichText {
			it.Preview, it.Truncated = b.preview(e.ID, e.Kind == history.KindRichText)
		}
		out = append(out, it)
	}
	return out
}

// preview lit le texte d'un element et en renvoie le debut. La copie lue est
// effacee aussitot.
func (b *uiBackend) preview(id string, rich bool) (string, bool) {
	item, err := b.d.History.Get(id)
	if err != nil {
		return "", false
	}
	defer crypto.Zeroize(item.Data)
	text, html, err := clipboard.DecodePayload(rich, item.Data)
	if err != nil {
		return "", false
	}
	if len(text) == 0 && len(html) > 0 {
		return "[Texte enrichi]", false
	}
	return ui.Preview(text, ui.PreviewRunes)
}

func (b *uiBackend) UseHistory(id string) error {
	err := b.d.App.UseHistoryItem(id)
	switch {
	case errors.Is(err, history.ErrNotFound):
		return ui.ErrNotFound
	case errors.Is(err, ErrNoClipboard):
		return &ui.UserError{Msg: "Presse-papiers indisponible."}
	case err != nil:
		return &ui.UserError{Msg: "Impossible de remettre cet élément dans le presse-papiers."}
	}
	return nil
}

func (b *uiBackend) DeleteHistory(id string) error {
	if b.d.History == nil || !b.d.History.Remove(id) {
		return ui.ErrNotFound
	}
	return nil
}

func (b *uiBackend) ClearHistory() {
	if b.d.History != nil {
		b.d.History.Clear()
	}
}

func (b *uiBackend) SetPaused(p bool) { b.d.App.SetPaused(p) }

func (b *uiBackend) StartPairing() (ui.Pairing, error) {
	if b.d.StartPairing == nil {
		return ui.Pairing{}, &ui.UserError{Msg: "Appairage indisponible."}
	}
	if err := b.d.StartPairing(); err != nil {
		return ui.Pairing{}, err
	}
	return b.CurrentPairing(), nil
}

func (b *uiBackend) CurrentPairing() ui.Pairing {
	qr, exp, ok := b.d.App.CurrentPairing()
	if !ok {
		return ui.Pairing{}
	}
	return ui.PairingFromQR(qr, qr.Size, exp)
}

func (b *uiBackend) CancelPairing() { b.d.App.CancelPairing() }

func (b *uiBackend) Settings() config.Settings { return b.d.App.Settings() }

func (b *uiBackend) SaveSettings(s config.Settings) (ui.SaveResult, error) {
	if err := s.Validate(); err != nil {
		return ui.SaveResult{}, &ui.UserError{Msg: err.Error()}
	}
	old := b.d.App.Settings()
	if b.d.SaveSettings != nil {
		if err := b.d.SaveSettings(s); err != nil {
			return ui.SaveResult{}, &ui.UserError{Msg: "Enregistrement des paramètres impossible."}
		}
	}
	b.d.App.SetSettings(s)
	return ui.SaveResult{RestartRequired: s.Network.Port != old.Network.Port}, nil
}

func (b *uiBackend) SendFile() error {
	if b.d.SendFile == nil {
		return &ui.UserError{Msg: "Envoi de fichier indisponible."}
	}
	return b.d.SendFile()
}

func (b *uiBackend) Unpair(id string) error {
	if b.d.Unpair == nil {
		return &ui.UserError{Msg: "Action indisponible."}
	}
	return b.d.Unpair(id)
}

func (b *uiBackend) Quit() {
	if b.d.Quit != nil {
		b.d.Quit()
	}
}
