// Package config definit les parametres d'Elyon (PC), leurs valeurs par defaut
// (cahier des charges, section parametres fonctionnels) et leur validation.
// Aucune valeur n'est acceptee sans verification : un fichier de parametres
// invalide est refuse, jamais corrige en silence.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

const (
	// CurrentVersion est la version du format des parametres.
	CurrentVersion = 1

	DefaultPort               = 41234
	DefaultAutoAcceptMaxBytes = 10 << 20 // 10 Mio

	MinPort            = 1024
	MaxPort            = 65535
	MaxAutoAcceptBytes = 1 << 30 // 1 Gio
	MaxReceiveDirLen   = 260
	MaxFileBytes       = 64 << 10 // taille maximale d'un fichier de parametres
)

var (
	ErrInvalidJSON  = errors.New("config: JSON invalide")
	ErrTooLarge     = errors.New("config: fichier de parametres trop volumineux")
	ErrNewerVersion = errors.New("config: parametres ecrits par une version plus recente d'Elyon")
)

// Direction est le sens de synchronisation du presse-papiers.
type Direction string

const (
	DirBoth      Direction = "both"
	DirPCToPhone Direction = "pc-to-phone"
	DirPhoneToPC Direction = "phone-to-pc"
)

// HistoryTTL est la duree de vie de l'historique du presse-papiers.
type HistoryTTL string

const (
	TTL15Minutes HistoryTTL = "15m"
	TTL1Hour     HistoryTTL = "1h"
	TTLSession   HistoryTTL = "session" // jusqu'a la fermeture ou la purge manuelle
)

type SyncSettings struct {
	Direction Direction `json:"direction"`
	RichText  bool      `json:"rich_text"`
}

type FileSettings struct {
	// AutoAcceptMaxBytes : en dessous, les fichiers sont acceptes sans demander
	// (0 = toujours demander).
	AutoAcceptMaxBytes int64 `json:"auto_accept_max_bytes"`
	// ReceiveDir : dossier de reception ; vide = Downloads\Elyon.
	ReceiveDir string `json:"receive_dir"`
}

type NetworkSettings struct {
	Port          int  `json:"port"`
	AutoReconnect bool `json:"auto_reconnect"`
}

type SecuritySettings struct {
	FilterPasswordManagers bool       `json:"filter_password_managers"`
	HistoryTTL             HistoryTTL `json:"history_ttl"`
}

type SystemSettings struct {
	StartInTray           bool `json:"start_in_tray"`
	DiscreetNotifications bool `json:"discreet_notifications"`
}

// Settings regroupe tous les parametres.
type Settings struct {
	Version  int              `json:"version"`
	Sync     SyncSettings     `json:"sync"`
	Files    FileSettings     `json:"files"`
	Network  NetworkSettings  `json:"network"`
	Security SecuritySettings `json:"security"`
	System   SystemSettings   `json:"system"`
}

// Default renvoie les valeurs par defaut du cahier des charges.
func Default() Settings {
	return Settings{
		Version:  CurrentVersion,
		Sync:     SyncSettings{Direction: DirBoth, RichText: true},
		Files:    FileSettings{AutoAcceptMaxBytes: DefaultAutoAcceptMaxBytes},
		Network:  NetworkSettings{Port: DefaultPort, AutoReconnect: true},
		Security: SecuritySettings{FilterPasswordManagers: true, HistoryTTL: TTL1Hour},
		System:   SystemSettings{StartInTray: true, DiscreetNotifications: true},
	}
}

// ValidationError liste tous les problemes trouves.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "config: parametres invalides : " + strings.Join(e.Problems, " ; ")
}

// Validate verifie toutes les valeurs et renvoie *ValidationError au besoin.
func (s Settings) Validate() error {
	var p []string
	if s.Version != CurrentVersion {
		p = append(p, fmt.Sprintf("version %d non supportee", s.Version))
	}
	switch s.Sync.Direction {
	case DirBoth, DirPCToPhone, DirPhoneToPC:
	default:
		p = append(p, fmt.Sprintf("sync.direction inconnue : %q", s.Sync.Direction))
	}
	if s.Files.AutoAcceptMaxBytes < 0 || s.Files.AutoAcceptMaxBytes > MaxAutoAcceptBytes {
		p = append(p, fmt.Sprintf("files.auto_accept_max_bytes hors limites (0 a %d)", MaxAutoAcceptBytes))
	}
	if err := checkReceiveDir(s.Files.ReceiveDir); err != nil {
		p = append(p, "files.receive_dir : "+err.Error())
	}
	if s.Network.Port < MinPort || s.Network.Port > MaxPort {
		p = append(p, fmt.Sprintf("network.port hors limites (%d a %d)", MinPort, MaxPort))
	}
	switch s.Security.HistoryTTL {
	case TTL15Minutes, TTL1Hour, TTLSession:
	default:
		p = append(p, fmt.Sprintf("security.history_ttl inconnue : %q", s.Security.HistoryTTL))
	}
	if len(p) > 0 {
		return &ValidationError{Problems: p}
	}
	return nil
}

func checkReceiveDir(dir string) error {
	if len(dir) > MaxReceiveDirLen {
		return fmt.Errorf("trop long (%d caracteres maximum)", MaxReceiveDirLen)
	}
	for _, r := range dir {
		if r < 0x20 || r == 0x7f {
			return errors.New("caractere de controle interdit")
		}
	}
	for _, part := range strings.FieldsFunc(dir, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return errors.New("'..' interdit")
		}
	}
	return nil
}

// HistoryTTLDuration convertit la duree de vie de l'historique (0 = pas
// d'expiration automatique).
func (s Settings) HistoryTTLDuration() time.Duration {
	switch s.Security.HistoryTTL {
	case TTL15Minutes:
		return 15 * time.Minute
	case TTL1Hour:
		return time.Hour
	}
	return 0
}

// ReceiveDirOrDefault renvoie le dossier de reception, ou Downloads\Elyon dans
// le dossier personnel donne si aucun n'est configure.
func (s Settings) ReceiveDirOrDefault(userHome string) string {
	if s.Files.ReceiveDir != "" {
		return s.Files.ReceiveDir
	}
	return filepath.Join(userHome, "Downloads", "Elyon")
}

// Parse lit des parametres au format JSON. Les champs absents gardent leur
// valeur par defaut ; les champs inconnus, les types incorrects, les donnees
// superflues et les valeurs hors limites sont refuses.
func Parse(data []byte) (Settings, error) {
	if len(data) > MaxFileBytes {
		return Settings{}, ErrTooLarge
	}
	s := Default()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Settings{}, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return Settings{}, fmt.Errorf("%w: donnees apres l'objet", ErrInvalidJSON)
	}
	if s.Version > CurrentVersion {
		return Settings{}, ErrNewerVersion
	}
	if err := s.Validate(); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// Marshal verifie puis encode les parametres en JSON indente.
func (s Settings) Marshal() ([]byte, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return json.MarshalIndent(s, "", "  ")
}
