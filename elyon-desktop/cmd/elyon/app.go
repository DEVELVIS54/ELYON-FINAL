// Commande elyon : application Windows qui relie le presse-papiers, le
// serveur reseau, l'historique et l'icone de la zone de notification.
//
// Ce fichier contient la logique portable (testable sans Windows) ; le
// demarrage et l'arret sont dans main_windows.go.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"time"

	"elyon/internal/clipboard"
	"elyon/internal/config"
	"elyon/internal/crypto"
	"elyon/internal/history"
	"elyon/internal/net"
	"elyon/internal/pairing"
	"elyon/internal/protocol"
	"elyon/internal/transfer"
)

// Peer est un telephone connecte (*net.Conn convient).
type Peer = transfer.Peer

// FileHandler traite les trames de fichier (*transfer.Manager convient).
type FileHandler interface {
	Handle(p transfer.Peer, t protocol.FrameType, payload []byte) bool
}

// ClipboardWriter ecrit dans le presse-papiers local (*clipboard.Listener convient).
type ClipboardWriter interface {
	Write(text, html []byte) error
}

// AppConfig decrit les dependances de l'application.
type AppConfig struct {
	Settings  config.Settings
	Clipboard ClipboardWriter
	History   *history.History
	// Files recoit les trames de fichier. Peut etre nil.
	Files FileHandler
	// Peers renvoie les telephones connectes.
	Peers func() []Peer
	// NewID fabrique un identifiant d'element (pairing.NewUUID par defaut).
	NewID func() (string, error)
	// Now donne l'heure (time.Now par defaut).
	Now func() time.Time
	// OnPairingClosed est appele quand la session d'appairage se ferme.
	OnPairingClosed func(pairing.State)
	// OnChange est appele quand l'historique change (fenetre a rafraichir).
	// Peut etre nil.
	OnChange func()
	// Logf recoit des messages sans donnees personnelles. Peut etre nil.
	Logf func(format string, args ...any)
}

// App relie le presse-papiers local aux telephones connectes.
type App struct {
	cfg AppConfig

	mu       sync.Mutex
	settings config.Settings
	paused   bool
	pairing  *pairing.Session
	pairQR   *pairing.QR
}

// NewApp cree l'application.
func NewApp(cfg AppConfig) *App {
	if cfg.NewID == nil {
		cfg.NewID = pairing.NewUUID
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Peers == nil {
		cfg.Peers = func() []Peer { return nil }
	}
	return &App{cfg: cfg, settings: cfg.Settings}
}

func (a *App) logf(format string, args ...any) {
	if a.cfg.Logf != nil {
		a.cfg.Logf(format, args...)
	}
}

// Paused indique si la synchronisation est en pause.
func (a *App) Paused() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.paused
}

// SetPaused met la synchronisation en pause ou la reprend.
func (a *App) SetPaused(p bool) {
	a.mu.Lock()
	a.paused = p
	a.mu.Unlock()
}

// TogglePause inverse la pause et renvoie le nouvel etat.
func (a *App) TogglePause() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.paused = !a.paused
	return a.paused
}

// Settings renvoie les parametres en cours.
func (a *App) Settings() config.Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

// SetSettings remplace les parametres (la duree de l'historique suit).
func (a *App) SetSettings(s config.Settings) {
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	if a.cfg.History != nil {
		a.cfg.History.SetTTL(s.HistoryTTLDuration())
	}
}

// policy renvoie ce que les parametres et la pause autorisent.
func (a *App) policy() (toPhone, fromPhone, rich bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.paused {
		return false, false, false
	}
	d := a.settings.Sync.Direction
	return d != config.DirPhoneToPC, d != config.DirPCToPhone, a.settings.Sync.RichText
}

// OnLocalCopy traite une copie faite sur le PC : elle est ajoutee a
// l'historique puis envoyee a tous les telephones connectes. Renvoie le nombre
// de telephones atteints.
func (a *App) OnLocalCopy(ev clipboard.Event) int {
	toPhone, _, rich := a.policy()
	if !toPhone {
		return 0
	}
	html := ev.HTML
	if !rich {
		html = nil
	}
	payload, isRich, err := clipboard.EncodePayload(ev.Text, html)
	if err != nil {
		a.logf("copie locale ignoree : %v", err)
		return 0
	}
	a.remember(payload, isRich, history.OriginLocal, "")
	return a.sendAll(frameType(isRich), payload, "")
}

// OnMessage traite un message applicatif recu d'un telephone. Les fichiers
// ne dependent ni de la pause ni de la direction, qui concernent le
// presse-papiers.
func (a *App) OnMessage(p Peer, t protocol.FrameType, payload []byte) {
	switch t {
	case protocol.TypeClipText, protocol.TypeClipRichText:
		a.onRemoteClip(p.PeerUUID(), t == protocol.TypeClipRichText, payload)
	case protocol.TypeFileOffer, protocol.TypeFileBlock, protocol.TypeFileEnd,
		protocol.TypeFileAccept, protocol.TypeFileCancel:
		if a.cfg.Files == nil || !a.cfg.Files.Handle(p, t, payload) {
			a.logf("trame de fichier 0x%02x ignoree", byte(t))
		}
	default:
		a.logf("trame 0x%02x inattendue ignoree", byte(t))
	}
}

func (a *App) onRemoteClip(peer string, isRich bool, payload []byte) {
	_, fromPhone, rich := a.policy()
	if !fromPhone {
		return
	}
	text, html, err := clipboard.DecodePayload(isRich, payload)
	if err != nil {
		a.logf("presse-papiers distant rejete : %v", err)
		return
	}
	if !rich && len(html) > 0 {
		html = nil
		if len(text) == 0 {
			return
		}
		if payload, isRich, err = clipboard.EncodePayload(text, nil); err != nil {
			return
		}
	}
	if a.cfg.Clipboard != nil {
		if err := a.cfg.Clipboard.Write(text, html); err != nil {
			a.logf("ecriture du presse-papiers impossible : %v", err)
			return
		}
	}
	a.remember(payload, isRich, history.OriginRemote, peer)
	// Les autres telephones recoivent aussi la copie, sauf si le PC n'envoie rien.
	if toPhone, _, _ := a.policy(); toPhone {
		a.sendAll(frameType(isRich), payload, peer)
	}
}

func frameType(rich bool) protocol.FrameType {
	if rich {
		return protocol.TypeClipRichText
	}
	return protocol.TypeClipText
}

// sendAll envoie une trame a tous les telephones sauf except.
func (a *App) sendAll(t protocol.FrameType, payload []byte, except string) int {
	n := 0
	for _, p := range a.cfg.Peers() {
		if p.PeerUUID() == except {
			continue
		}
		if err := p.Send(t, payload); err != nil {
			a.logf("envoi vers %s impossible : %v", shortID(p.PeerUUID()), err)
			continue
		}
		n++
	}
	return n
}

func (a *App) remember(payload []byte, rich bool, origin history.Origin, sender string) {
	if a.cfg.History == nil {
		return
	}
	id, err := a.cfg.NewID()
	if err != nil {
		return
	}
	kind := history.KindText
	if rich {
		kind = history.KindRichText
	}
	err = a.cfg.History.Add(history.Item{
		ID: id, Kind: kind, Origin: origin, SenderID: sender,
		Data: payload, TimestampMs: a.cfg.Now().UnixMilli(),
	})
	if err != nil && !errors.Is(err, history.ErrClosed) {
		a.logf("element non garde dans l'historique : %v", err)
	}
	if a.cfg.OnChange != nil {
		a.cfg.OnChange()
	}
}

// ErrNoClipboard : aucun presse-papiers n'est branche.
var ErrNoClipboard = errors.New("presse-papiers indisponible")

// UseHistoryItem remet un element de l'historique dans le presse-papiers du
// PC et le diffuse aux telephones (il redevient l'element actif). Renvoie
// history.ErrNotFound si l'element n'existe plus.
func (a *App) UseHistoryItem(id string) error {
	if a.cfg.History == nil {
		return history.ErrNotFound
	}
	it, err := a.cfg.History.Get(id)
	if err != nil {
		return err
	}
	defer crypto.Zeroize(it.Data)
	if it.Kind != history.KindText && it.Kind != history.KindRichText {
		return history.ErrNotFound
	}
	rich := it.Kind == history.KindRichText
	text, html, err := clipboard.DecodePayload(rich, it.Data)
	if err != nil {
		return err
	}
	if a.cfg.Clipboard == nil {
		return ErrNoClipboard
	}
	// L'anti-echo du presse-papiers empeche que cette ecriture revienne
	// comme une copie locale : la diffusion est faite ici.
	if err := a.cfg.Clipboard.Write(text, html); err != nil {
		return err
	}
	payload := append([]byte(nil), it.Data...)
	defer crypto.Zeroize(payload)
	a.remember(payload, rich, history.OriginLocal, "")
	if toPhone, _, _ := a.policy(); toPhone {
		a.sendAll(frameType(rich), payload, "")
	}
	return nil
}

// StartPairing ouvre une nouvelle session d'appairage (la precedente est
// annulee) et renvoie le QR code a afficher.
func (a *App) StartPairing(ip string, port int, deviceUUID string) (*pairing.QR, error) {
	a.CancelPairing()
	var sess *pairing.Session
	sess, err := pairing.NewSession(pairing.Config{
		IP: ip, Port: port, DeviceUUID: deviceUUID,
		OnClose: func(st pairing.State) { a.pairingClosed(sess, st) },
	})
	if err != nil {
		return nil, err
	}
	uri, err := sess.URI()
	if err != nil {
		sess.Cancel()
		return nil, err
	}
	qr, err := pairing.EncodeQR([]byte(uri))
	if err != nil {
		sess.Cancel()
		return nil, err
	}
	a.mu.Lock()
	a.pairing = sess
	a.pairQR = qr
	a.mu.Unlock()
	return qr, nil
}

func (a *App) pairingClosed(sess *pairing.Session, st pairing.State) {
	a.mu.Lock()
	if a.pairing == sess {
		a.pairing = nil
		a.pairQR = nil
	}
	a.mu.Unlock()
	if a.cfg.OnPairingClosed != nil {
		a.cfg.OnPairingClosed(st)
	}
}

// CancelPairing annule la session d'appairage en cours, s'il y en a une.
func (a *App) CancelPairing() {
	a.mu.Lock()
	sess := a.pairing
	a.pairing = nil
	a.pairQR = nil
	a.mu.Unlock()
	if sess != nil {
		sess.Cancel()
	}
}

// Pairing indique si une session d'appairage est ouverte.
func (a *App) Pairing() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pairing != nil
}

// CurrentPairing renvoie le QR code et l'expiration de la session ouverte.
func (a *App) CurrentPairing() (*pairing.QR, time.Time, bool) {
	a.mu.Lock()
	sess, qr := a.pairing, a.pairQR
	a.mu.Unlock()
	if sess == nil || qr == nil {
		return nil, time.Time{}, false
	}
	return qr, sess.ExpiresAt(), true
}

// PairingSession sert de ServerConfig.Pairing pour le serveur reseau.
func (a *App) PairingSession() net.PairingSession {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pairing == nil {
		return nil // pas de (*pairing.Session)(nil) dans l'interface
	}
	return a.pairing
}

// shortID raccourcit un identifiant pour les journaux.
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// withoutPath retire le chemin d'une erreur de fichier (les journaux ne
// contiennent pas de chemins, qui peuvent reveler des noms personnels).
func withoutPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s : %w", pe.Op, pe.Err)
	}
	return err
}

// PairedPeers extrait les UUID des telephones appaires des noms du coffre.
func PairedPeers(names []string) []string {
	const prefix = "kmaster/"
	var out []string
	for _, n := range names {
		if len(n) > len(prefix) && n[:len(prefix)] == prefix {
			out = append(out, n[len(prefix):])
		}
	}
	return out
}
