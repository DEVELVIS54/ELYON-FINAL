// Package store conserve les secrets d'Elyon (cle K_master de chaque pair,
// parametres) dans un fichier local. Chaque secret est chiffre par un
// Protector (Windows DPAPI en production) avant d'etre ecrit : aucun secret
// n'est jamais ecrit en clair sur le disque.
package store

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"

	"elyon/internal/config"
	"elyon/internal/crypto"
)

const (
	fileName = "secrets.dat"
	// Limites : protegent contre un fichier enorme ou corrompu.
	MaxSecretBytes = 16 << 10
	MaxEntries     = 128
	MaxNameLen     = 128
	maxFileBytes   = 4 << 20

	settingsName = "settings"
	keyPrefix    = "kmaster/"
	formatV1     = 1
)

var (
	ErrNotFound       = errors.New("store: secret introuvable")
	ErrInvalidName    = errors.New("store: nom de secret invalide")
	ErrEmptySecret    = errors.New("store: secret vide")
	ErrSecretTooLarge = errors.New("store: secret trop volumineux")
	ErrStoreFull      = errors.New("store: nombre maximal de secrets atteint")
	ErrCorrupt        = errors.New("store: fichier de secrets corrompu")
	ErrDecrypt        = errors.New("store: dechiffrement impossible (autre utilisateur, autre machine ou donnees alterees)")
	ErrUnsupported    = errors.New("store: protection des secrets non disponible sur ce systeme")
	ErrInvalidPeerID  = errors.New("store: identifiant de pair invalide (UUID attendu)")
	ErrInvalidKey     = errors.New("store: cle de 32 octets attendue")
)

// Protector chiffre et dechiffre un secret. entropy lie le resultat a un
// contexte : un blob protege pour un nom ne peut pas etre rejoue sous un autre.
type Protector interface {
	Protect(plaintext, entropy []byte) ([]byte, error)
	Unprotect(blob, entropy []byte) ([]byte, error)
}

var (
	nameRe = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,128}$`)
	uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

type fileFormat struct {
	Version int               `json:"version"`
	Entries map[string]string `json:"entries"` // nom -> blob protege, en base64
}

// Store est un coffre de secrets adosse a un fichier. Il est sur pour un usage
// concurrent.
type Store struct {
	mu      sync.Mutex
	path    string
	p       Protector
	entries map[string][]byte // nom -> blob protege
}

// DefaultDir renvoie le dossier de donnees d'Elyon (%LOCALAPPDATA%\Elyon).
func DefaultDir() (string, error) {
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return filepath.Join(d, "Elyon"), nil
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "Elyon"), nil
}

// OpenDefault ouvre le coffre standard : DPAPI dans le dossier de donnees
// d'Elyon. Il renvoie ErrUnsupported hors de Windows.
func OpenDefault() (*Store, error) {
	p, err := newDefaultProtector()
	if err != nil {
		return nil, err
	}
	dir, err := DefaultDir()
	if err != nil {
		return nil, err
	}
	return Open(dir, p)
}

// Open ouvre (ou cree) un coffre dans dir. Un fichier corrompu n'est jamais
// ecrase : Open renvoie ErrCorrupt.
func Open(dir string, p Protector) (*Store, error) {
	if p == nil {
		return nil, ErrUnsupported
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, fileName), p: p, entries: map[string][]byte{}}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	f, err := os.Open(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxFileBytes {
		return fmt.Errorf("%w: fichier trop volumineux", ErrCorrupt)
	}
	var ff fileFormat
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ff); err != nil || ff.Version != formatV1 || len(ff.Entries) > MaxEntries {
		return ErrCorrupt
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return ErrCorrupt
	}
	for name, b64 := range ff.Entries {
		blob, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(blob) == 0 || !nameRe.MatchString(name) {
			return ErrCorrupt
		}
		s.entries[name] = blob
	}
	return nil
}

func entropyFor(name string) []byte { return []byte("elyon-store-v1:" + name) }

// Put chiffre et enregistre un secret (remplace l'existant). L'appelant reste
// responsable d'effacer sa propre copie (crypto.Zeroize).
func (s *Store) Put(name string, secret []byte) error {
	if !nameRe.MatchString(name) {
		return ErrInvalidName
	}
	if len(secret) == 0 {
		return ErrEmptySecret
	}
	if len(secret) > MaxSecretBytes {
		return ErrSecretTooLarge
	}
	blob, err := s.p.Protect(secret, entropyFor(name))
	if err != nil {
		return fmt.Errorf("store: protection du secret: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, existed := s.entries[name]
	if !existed && len(s.entries) >= MaxEntries {
		return ErrStoreFull
	}
	s.entries[name] = blob
	if err := s.saveLocked(); err != nil {
		if existed {
			s.entries[name] = old
		} else {
			delete(s.entries, name)
		}
		return err
	}
	return nil
}

// Get renvoie une copie du secret. L'appelant doit l'effacer (crypto.Zeroize)
// quand il n'en a plus besoin.
func (s *Store) Get(name string) ([]byte, error) {
	if !nameRe.MatchString(name) {
		return nil, ErrInvalidName
	}
	s.mu.Lock()
	blob, ok := s.entries[name]
	s.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	secret, err := s.p.Unprotect(blob, entropyFor(name))
	if err != nil {
		return nil, ErrDecrypt
	}
	return secret, nil
}

// Delete supprime un secret (sans erreur s'il n'existe pas).
func (s *Store) Delete(name string) error {
	if !nameRe.MatchString(name) {
		return ErrInvalidName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.entries[name]
	if !ok {
		return nil
	}
	delete(s.entries, name)
	if err := s.saveLocked(); err != nil {
		s.entries[name] = old
		return err
	}
	return nil
}

// List renvoie les noms des secrets, tries.
func (s *Store) List() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.entries))
	for n := range s.entries {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// saveLocked ecrit le fichier de facon atomique (fichier temporaire puis
// renommage) : une coupure ne laisse jamais un fichier a moitie ecrit.
func (s *Store) saveLocked() error {
	ff := fileFormat{Version: formatV1, Entries: make(map[string]string, len(s.entries))}
	for n, b := range s.entries {
		ff.Entries[n] = base64.StdEncoding.EncodeToString(b)
	}
	data, err := json.Marshal(ff)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "secrets-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { tmp.Close(); os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// SaveSettings enregistre les parametres (chiffres comme n'importe quel secret).
func (s *Store) SaveSettings(set config.Settings) error {
	data, err := set.Marshal()
	if err != nil {
		return err
	}
	defer crypto.Zeroize(data)
	return s.Put(settingsName, data)
}

// LoadSettings relit les parametres. S'il n'y en a pas encore, il renvoie les
// valeurs par defaut. Des parametres illisibles ou invalides renvoient une
// erreur : ils ne sont jamais remplaces en silence.
func (s *Store) LoadSettings() (config.Settings, error) {
	data, err := s.Get(settingsName)
	if errors.Is(err, ErrNotFound) {
		return config.Default(), nil
	}
	if err != nil {
		return config.Settings{}, err
	}
	defer crypto.Zeroize(data)
	return config.Parse(data)
}

// PutKey enregistre la cle K_master (32 octets) d'un pair identifie par son UUID.
func (s *Store) PutKey(peerUUID string, key []byte) error {
	if !uuidRe.MatchString(peerUUID) {
		return ErrInvalidPeerID
	}
	if len(key) != crypto.KeySize {
		return ErrInvalidKey
	}
	return s.Put(keyPrefix+peerUUID, key)
}

// GetKey renvoie une copie de la cle K_master d'un pair (a effacer apres usage).
func (s *Store) GetKey(peerUUID string) ([]byte, error) {
	if !uuidRe.MatchString(peerUUID) {
		return nil, ErrInvalidPeerID
	}
	return s.Get(keyPrefix + peerUUID)
}

// DeleteKey oublie un pair (desappairage).
func (s *Store) DeleteKey(peerUUID string) error {
	if !uuidRe.MatchString(peerUUID) {
		return ErrInvalidPeerID
	}
	return s.Delete(keyPrefix + peerUUID)
}
