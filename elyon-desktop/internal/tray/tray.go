// Package tray affiche Elyon dans la zone de notification de Windows : icone,
// info-bulle d'etat, menu contextuel, notifications et fenetre du QR code
// d'appairage. La partie portable (contenu du menu et de l'info-bulle) est ici
// et se teste sans Windows ; l'implementation Win32 est dans tray_windows.go.
package tray

import (
	"errors"
	"fmt"
)

// Command identifie une entree du menu.
type Command int

const (
	CmdNone         Command = 0
	CmdPair         Command = 1
	CmdPause        Command = 2
	CmdClearHistory Command = 3
	CmdUnpairAll    Command = 4
	CmdQuit         Command = 5
	CmdSendFile     Command = 6
	CmdOpen         Command = 7 // ouvrir la fenetre Elyon (aussi : clic gauche)
)

// ErrUnsupported est renvoyee hors de Windows.
var ErrUnsupported = errors.New("tray: zone de notification disponible seulement sous Windows")

// State est l'etat affiche par l'icone.
type State struct {
	Connected int  // telephones connectes
	Paired    int  // telephones appaires
	Paused    bool // synchronisation en pause
	Pairing   bool // QR code affiche
}

// Item est une entree du menu (Separator : ligne de separation).
type Item struct {
	Cmd       Command
	Label     string
	Disabled  bool
	Checked   bool
	Separator bool
}

// StatusText resume l'etat en une ligne.
func StatusText(s State) string {
	switch {
	case s.Paired == 0:
		return "Aucun telephone appaire"
	case s.Connected == 0:
		return "Aucun telephone connecte"
	case s.Connected == 1:
		return "1 telephone connecte"
	}
	return fmt.Sprintf("%d telephones connectes", s.Connected)
}

// Tooltip renvoie l'info-bulle de l'icone (127 caracteres au plus).
func Tooltip(s State) string {
	t := "Elyon - " + StatusText(s)
	if s.Paused {
		t += " (en pause)"
	}
	if len(t) > 127 {
		t = t[:127]
	}
	return t
}

// Menu renvoie les entrees du menu contextuel pour un etat donne.
func Menu(s State) []Item {
	pair := Item{Cmd: CmdPair, Label: "Appairer un telephone..."}
	if s.Pairing {
		pair = Item{Cmd: CmdPair, Label: "Appairage en cours...", Disabled: true}
	}
	pause := Item{Cmd: CmdPause, Label: "Mettre la synchronisation en pause"}
	if s.Paused {
		pause = Item{Cmd: CmdPause, Label: "Synchronisation en pause", Checked: true}
	}
	return []Item{
		{Label: StatusText(s), Disabled: true},
		{Separator: true},
		{Cmd: CmdOpen, Label: "Ouvrir Elyon"},
		pair,
		{Cmd: CmdSendFile, Label: "Envoyer un fichier...", Disabled: s.Connected == 0},
		pause,
		{Cmd: CmdClearHistory, Label: "Vider l'historique"},
		{Cmd: CmdUnpairAll, Label: "Oublier les telephones appaires", Disabled: s.Paired == 0},
		{Separator: true},
		{Cmd: CmdQuit, Label: "Quitter Elyon"},
	}
}

// Config decrit l'icone.
type Config struct {
	// OnCommand est appele (dans une goroutine a part) pour chaque choix du menu.
	OnCommand func(Command)
	// OnQRClosed est appele quand l'utilisateur ferme la fenetre du QR code.
	OnQRClosed func()
}

// QRCode est ce que la fenetre d'appairage dessine (pairing.QR convient).
type QRCode interface {
	Black(x, y int) bool
}
