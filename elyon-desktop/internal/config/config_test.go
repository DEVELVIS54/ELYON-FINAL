package config

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const goldenDefault = `{
  "version": 1,
  "sync": {
    "direction": "both",
    "rich_text": true
  },
  "files": {
    "auto_accept_max_bytes": 10485760,
    "receive_dir": ""
  },
  "network": {
    "port": 41234,
    "auto_reconnect": true
  },
  "security": {
    "filter_password_managers": true,
    "history_ttl": "1h"
  },
  "system": {
    "start_in_tray": true,
    "discreet_notifications": true
  }
}`

func TestDefaultMatchesSpecification(t *testing.T) {
	d := Default()
	if err := d.Validate(); err != nil {
		t.Fatalf("les valeurs par defaut doivent etre valides: %v", err)
	}
	if d.Sync.Direction != DirBoth || !d.Sync.RichText {
		t.Fatal("synchronisation : bidirectionnelle, texte enrichi actif")
	}
	if d.Files.AutoAcceptMaxBytes != 10<<20 || d.Files.ReceiveDir != "" {
		t.Fatal("fichiers : seuil de 10 Mio, dossier par defaut")
	}
	if d.Network.Port != 41234 || !d.Network.AutoReconnect {
		t.Fatal("reseau : port 41234, reconnexion automatique")
	}
	if !d.Security.FilterPasswordManagers || d.Security.HistoryTTL != TTL1Hour {
		t.Fatal("securite : filtrage actif, duree de vie d'une heure")
	}
	if !d.System.StartInTray || !d.System.DiscreetNotifications {
		t.Fatal("systeme : demarrage dans la zone de notification, notifications discretes")
	}
}

func TestGoldenJSON(t *testing.T) {
	b, err := Default().Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != goldenDefault {
		t.Fatalf("le format JSON a change :\n%s", b)
	}
}

func TestParseKeepsDefaultsForMissingFields(t *testing.T) {
	s, err := Parse([]byte(`{}`))
	if err != nil || s != Default() {
		t.Fatalf("{} doit donner les valeurs par defaut: %v %+v", err, s)
	}
	s, err = Parse([]byte(`{"network": {"port": 5000}, "security": {"history_ttl": "15m"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Network.Port != 5000 || !s.Network.AutoReconnect || s.Security.HistoryTTL != TTL15Minutes || !s.Security.FilterPasswordManagers {
		t.Fatalf("surcharge partielle incorrecte: %+v", s)
	}
}

func TestParseRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want error
	}{
		{"vide", ``, ErrInvalidJSON},
		{"pas du JSON", `abc`, ErrInvalidJSON},
		{"champ inconnu", `{"inconnu": 1}`, ErrInvalidJSON},
		{"champ inconnu imbrique", `{"network": {"ports": 1}}`, ErrInvalidJSON},
		{"mauvais type", `{"network": {"port": "41234"}}`, ErrInvalidJSON},
		{"donnees apres l'objet", `{} {}`, ErrInvalidJSON},
		{"texte apres l'objet", `{} x`, ErrInvalidJSON},
		{"version plus recente", `{"version": 2}`, ErrNewerVersion},
	}
	for _, tc := range cases {
		if _, err := Parse([]byte(tc.in)); !errors.Is(err, tc.want) {
			t.Errorf("%s: erreur %v, attendu %v", tc.name, err, tc.want)
		}
	}
	if _, err := Parse([]byte(strings.Repeat(" ", MaxFileBytes+1))); !errors.Is(err, ErrTooLarge) {
		t.Error("fichier trop gros accepte")
	}
}

func TestValidateRejectsOutOfRangeValues(t *testing.T) {
	mutations := []struct {
		name   string
		mutate func(*Settings)
	}{
		{"version 0", func(s *Settings) { s.Version = 0 }},
		{"version 2", func(s *Settings) { s.Version = 2 }},
		{"direction inconnue", func(s *Settings) { s.Sync.Direction = "sideways" }},
		{"direction vide", func(s *Settings) { s.Sync.Direction = "" }},
		{"seuil negatif", func(s *Settings) { s.Files.AutoAcceptMaxBytes = -1 }},
		{"seuil trop grand", func(s *Settings) { s.Files.AutoAcceptMaxBytes = MaxAutoAcceptBytes + 1 }},
		{"dossier avec ..", func(s *Settings) { s.Files.ReceiveDir = `C:\Users\x\..\..\Windows` }},
		{"dossier avec .. unix", func(s *Settings) { s.Files.ReceiveDir = "a/../b" }},
		{"dossier avec NUL", func(s *Settings) { s.Files.ReceiveDir = "a\x00b" }},
		{"dossier trop long", func(s *Settings) { s.Files.ReceiveDir = strings.Repeat("a", MaxReceiveDirLen+1) }},
		{"port 80", func(s *Settings) { s.Network.Port = 80 }},
		{"port 1023", func(s *Settings) { s.Network.Port = 1023 }},
		{"port 65536", func(s *Settings) { s.Network.Port = 65536 }},
		{"port negatif", func(s *Settings) { s.Network.Port = -5 }},
		{"duree inconnue", func(s *Settings) { s.Security.HistoryTTL = "2h" }},
	}
	for _, m := range mutations {
		s := Default()
		m.mutate(&s)
		var ve *ValidationError
		if err := s.Validate(); !errors.As(err, &ve) {
			t.Errorf("%s: aurait du etre refuse", m.name)
		}
		if _, err := s.Marshal(); err == nil {
			t.Errorf("%s: Marshal doit refuser des parametres invalides", m.name)
		}
	}
}

func TestValidateAcceptsBoundaryValues(t *testing.T) {
	for _, port := range []int{MinPort, MaxPort} {
		s := Default()
		s.Network.Port = port
		if err := s.Validate(); err != nil {
			t.Errorf("port %d refuse: %v", port, err)
		}
	}
	for _, size := range []int64{0, MaxAutoAcceptBytes} {
		s := Default()
		s.Files.AutoAcceptMaxBytes = size
		if err := s.Validate(); err != nil {
			t.Errorf("seuil %d refuse: %v", size, err)
		}
	}
	s := Default()
	s.Files.ReceiveDir = `D:\Recus\Elyon`
	if err := s.Validate(); err != nil {
		t.Errorf("dossier valide refuse: %v", err)
	}
	s.Files.ReceiveDir = "dossier..avec..points"
	if err := s.Validate(); err != nil {
		t.Errorf("'..' au milieu d'un nom n'est pas un parcours: %v", err)
	}
}

func TestValidationErrorListsAllProblems(t *testing.T) {
	s := Default()
	s.Network.Port = 1
	s.Sync.Direction = "x"
	s.Security.HistoryTTL = "y"
	var ve *ValidationError
	if err := s.Validate(); !errors.As(err, &ve) || len(ve.Problems) != 3 {
		t.Fatalf("trois problemes attendus: %v", err)
	}
	if !strings.Contains(ve.Error(), "network.port") || !strings.Contains(ve.Error(), "sync.direction") || !strings.Contains(ve.Error(), "security.history_ttl") {
		t.Fatalf("message incomplet: %v", ve)
	}
}

func TestMarshalParseRoundTrip(t *testing.T) {
	s := Default()
	s.Sync.Direction = DirPhoneToPC
	s.Files.ReceiveDir = `E:\Elyon`
	s.Files.AutoAcceptMaxBytes = 0
	s.Network.Port = 50000
	s.Security.HistoryTTL = TTLSession
	s.Security.FilterPasswordManagers = false
	s.System.StartInTray = false
	b, err := s.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	back, err := Parse(b)
	if err != nil || back != s {
		t.Fatalf("aller-retour incorrect: %v\n%+v\n%+v", err, s, back)
	}
}

func TestHistoryTTLDuration(t *testing.T) {
	cases := map[HistoryTTL]time.Duration{TTL15Minutes: 15 * time.Minute, TTL1Hour: time.Hour, TTLSession: 0}
	for ttl, want := range cases {
		s := Default()
		s.Security.HistoryTTL = ttl
		if got := s.HistoryTTLDuration(); got != want {
			t.Errorf("%s: %v, attendu %v", ttl, got, want)
		}
	}
}

func TestReceiveDirOrDefault(t *testing.T) {
	s := Default()
	home := filepath.Join("home", "elvis")
	if got, want := s.ReceiveDirOrDefault(home), filepath.Join(home, "Downloads", "Elyon"); got != want {
		t.Fatalf("dossier par defaut %q, attendu %q", got, want)
	}
	s.Files.ReceiveDir = "ailleurs"
	if s.ReceiveDirOrDefault(home) != "ailleurs" {
		t.Fatal("le dossier configure doit etre utilise")
	}
}
