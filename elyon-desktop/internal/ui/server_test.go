package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"elyon/internal/config"
)

type fakeBackend struct {
	mu       sync.Mutex
	paused   bool
	cleared  int
	used     []string
	unpaired []string
	settings config.Settings
	pairing  Pairing
	quit     chan struct{}
}

func newFake() *fakeBackend {
	return &fakeBackend{settings: config.Default(), quit: make(chan struct{}, 1)}
}

func (f *fakeBackend) State() State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return State{Version: "test", Port: 41234, Paused: f.paused, Peers: []Peer{}}
}
func (f *fakeBackend) History() []HistoryItem {
	return []HistoryItem{{ID: "a", Kind: "text", Origin: "pc", Preview: "bonjour"}}
}
func (f *fakeBackend) UseHistory(id string) error {
	if id != "a" {
		return ErrNotFound
	}
	f.mu.Lock()
	f.used = append(f.used, id)
	f.mu.Unlock()
	return nil
}
func (f *fakeBackend) DeleteHistory(id string) error {
	if id != "a" {
		return ErrNotFound
	}
	return nil
}
func (f *fakeBackend) ClearHistory() { f.mu.Lock(); f.cleared++; f.mu.Unlock() }
func (f *fakeBackend) SetPaused(p bool) {
	f.mu.Lock()
	f.paused = p
	f.mu.Unlock()
}
func (f *fakeBackend) StartPairing() (Pairing, error) {
	f.pairing = Pairing{Active: true, Size: 1, Modules: "1", ExpiresAtMs: 1}
	return f.pairing, nil
}
func (f *fakeBackend) CurrentPairing() Pairing   { return f.pairing }
func (f *fakeBackend) CancelPairing()            { f.pairing = Pairing{} }
func (f *fakeBackend) Settings() config.Settings { return f.settings }
func (f *fakeBackend) SaveSettings(s config.Settings) (SaveResult, error) {
	restart := s.Network.Port != f.settings.Network.Port
	f.settings = s
	return SaveResult{RestartRequired: restart}, nil
}
func (f *fakeBackend) SendFile() error { return &UserError{Msg: "Aucun telephone connecte."} }
func (f *fakeBackend) Unpair(id string) error {
	f.mu.Lock()
	f.unpaired = append(f.unpaired, id)
	f.mu.Unlock()
	return nil
}
func (f *fakeBackend) Quit() { f.quit <- struct{}{} }

func start(t *testing.T) (*Server, *fakeBackend, *Hub) {
	t.Helper()
	b, hub := newFake(), NewHub()
	s, err := Listen(b, hub)
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve()
	t.Cleanup(func() { s.Close() })
	return s, b, hub
}

func call(t *testing.T, s *Server, method, path, body string, mod func(*http.Request)) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, "http://"+s.Addr()+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+s.Token())
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if mod != nil {
		mod(req)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}

func TestListensOnLoopbackOnly(t *testing.T) {
	s, _, _ := start(t)
	if !strings.HasPrefix(s.Addr(), "127.0.0.1:") {
		t.Fatalf("adresse %q : seule la boucle locale est permise", s.Addr())
	}
	if len(s.Token()) != 43 {
		t.Fatalf("jeton de %d caracteres, 43 attendus (32 octets)", len(s.Token()))
	}
	s2, _, _ := start(t)
	if s.Token() == s2.Token() {
		t.Fatal("deux serveurs ne doivent pas partager le meme jeton")
	}
}

func TestAccessControl(t *testing.T) {
	s, _, _ := start(t)
	cases := []struct {
		name string
		mod  func(*http.Request)
		want int
	}{
		{"sans jeton", func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{"mauvais jeton", func(r *http.Request) { r.Header.Set("Authorization", "Bearer x") }, 401},
		{"schema incorrect", func(r *http.Request) { r.Header.Set("Authorization", "Basic "+s.Token()) }, 401},
		{"Host etranger", func(r *http.Request) { r.Host = "evil.example:80" }, 403},
		{"localhost", func(r *http.Request) { r.Host = "localhost:" + strings.Split(s.Addr(), ":")[1] }, 403},
		{"navigateur (Origin)", func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, 403},
		{"navigateur (Sec-Fetch-Site)", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403},
		{"autorise", nil, 200},
	}
	for _, c := range cases {
		if code, _ := call(t, s, "GET", "/v1/state", "", c.mod); code != c.want {
			t.Errorf("%s : code %d, attendu %d", c.name, code, c.want)
		}
	}
}

func TestRoutes(t *testing.T) {
	s, b, _ := start(t)
	code, body := call(t, s, "GET", "/v1/history", "", nil)
	if code != 200 || !strings.Contains(body, `"preview":"bonjour"`) {
		t.Fatalf("historique : %d %s", code, body)
	}
	if code, _ := call(t, s, "POST", "/v1/history/a/use", "", nil); code != 204 {
		t.Fatalf("utiliser : %d", code)
	}
	if code, _ := call(t, s, "POST", "/v1/history/zz/use", "", nil); code != 404 {
		t.Fatalf("element inconnu : %d", code)
	}
	if code, _ := call(t, s, "DELETE", "/v1/history", "", nil); code != 204 || b.cleared != 1 {
		t.Fatalf("vider : %d", code)
	}
	if code, _ := call(t, s, "POST", "/v1/pause", `{"paused":true}`, nil); code != 204 || !b.paused {
		t.Fatalf("pause : %d", code)
	}
	if code, _ := call(t, s, "POST", "/v1/pause", `{"paused":true,"x":1}`, nil); code != 400 {
		t.Fatalf("champ inconnu accepte : %d", code)
	}
	if code, _ := call(t, s, "POST", "/v1/pause", `{}`, nil); code != 400 {
		t.Fatalf("champ manquant accepte : %d", code)
	}
	if code, _ := call(t, s, "POST", "/v1/pause", `{"paused":true}`, func(r *http.Request) {
		r.Header.Set("Content-Type", "text/plain")
	}); code != 415 {
		t.Fatalf("type de contenu non JSON accepte : %d", code)
	}
	code, body = call(t, s, "POST", "/v1/pairing", "", nil)
	if code != 200 || !strings.Contains(body, `"modules":"1"`) {
		t.Fatalf("appairage : %d %s", code, body)
	}
	if code, body := call(t, s, "POST", "/v1/files/send", "", nil); code != 409 || !strings.Contains(body, "Aucun telephone") {
		t.Fatalf("erreur utilisateur : %d %s", code, body)
	}
	if code, _ := call(t, s, "DELETE", "/v1/peers/abc", "", nil); code != 204 || b.unpaired[0] != "abc" {
		t.Fatalf("oublier un telephone : %d", code)
	}
	if code, _ := call(t, s, "DELETE", "/v1/peers", "", nil); code != 204 || b.unpaired[1] != "" {
		t.Fatalf("oublier tous : %d", code)
	}
	if code, _ := call(t, s, "GET", "/v1/inconnu", "", nil); code != 404 {
		t.Fatalf("route inconnue : %d", code)
	}
	if code, _ := call(t, s, "POST", "/v1/quit", "", nil); code != 204 {
		t.Fatalf("quitter : %d", code)
	}
	select {
	case <-b.quit:
	case <-time.After(2 * time.Second):
		t.Fatal("Quit non appele")
	}
}

func TestSettingsStrict(t *testing.T) {
	s, b, _ := start(t)
	code, body := call(t, s, "GET", "/v1/settings", "", nil)
	if code != 200 {
		t.Fatal(code)
	}
	set, err := config.Parse([]byte(body))
	if err != nil {
		t.Fatalf("parametres renvoyes illisibles : %v", err)
	}
	set.Network.Port = 50000
	data, _ := json.Marshal(set)
	code, body = call(t, s, "PUT", "/v1/settings", string(data), nil)
	if code != 200 || !strings.Contains(body, `"restart_required":true`) || b.settings.Network.Port != 50000 {
		t.Fatalf("enregistrement : %d %s", code, body)
	}
	set.Network.Port = 80
	data, _ = json.Marshal(set)
	code, body = call(t, s, "PUT", "/v1/settings", string(data), nil)
	if code != 400 || !strings.Contains(body, "network.port") || b.settings.Network.Port != 50000 {
		t.Fatalf("port invalide accepte : %d %s", code, body)
	}
	code, _ = call(t, s, "PUT", "/v1/settings", `{"version":1,"inconnu":true}`, nil)
	if code != 400 {
		t.Fatalf("champ inconnu accepte : %d", code)
	}
	big := `{"x":"` + strings.Repeat("a", maxBodyBytes) + `"}`
	if code, _ := call(t, s, "PUT", "/v1/settings", big, nil); code != 413 {
		t.Fatalf("corps trop gros : %d", code)
	}
}

func TestEventsWakeOnChange(t *testing.T) {
	s, _, hub := start(t)
	v := hub.Version()
	got := make(chan string, 1)
	go func() {
		_, body := call(t, s, "GET", "/v1/events?since="+itoa(v), "", nil)
		got <- body
	}()
	time.Sleep(50 * time.Millisecond)
	select {
	case <-got:
		t.Fatal("la requete d'attente ne doit pas repondre sans changement")
	default:
	}
	hub.Changed()
	select {
	case body := <-got:
		if !strings.Contains(body, `"version":`+itoa(v+1)) {
			t.Fatalf("version attendue %d : %s", v+1, body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pas de reveil apres un changement")
	}
	// Une version deja depassee repond immediatement.
	if code, body := call(t, s, "GET", "/v1/events?since=0", "", nil); code != 200 || !strings.Contains(body, "version") {
		t.Fatalf("since=0 : %d %s", code, body)
	}
	if code, _ := call(t, s, "GET", "/v1/events?since=abc", "", nil); code != 400 {
		t.Fatalf("since invalide : %d", code)
	}
}

func TestCloseReleasesWaiters(t *testing.T) {
	s, _, hub := start(t)
	done := make(chan struct{})
	go func() {
		req, _ := http.NewRequest("GET", "http://"+s.Addr()+"/v1/events?since="+itoa(hub.Version()), nil)
		req.Header.Set("Authorization", "Bearer "+s.Token())
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
		}
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	s.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close doit liberer les requetes en attente")
	}
}

func TestPairingFromQRAndPreview(t *testing.T) {
	q := diag{}
	p := PairingFromQR(q, 3, time.UnixMilli(1234))
	if p.Modules != "100010001" || p.Size != 3 || !p.Active || p.ExpiresAtMs != 1234 {
		t.Fatalf("QR : %+v", p)
	}
	s, cut := Preview([]byte("a\r\nb\x00c\x1b"), 10)
	if s != "a\nb c " || cut {
		t.Fatalf("apercu : %q %v", s, cut)
	}
	s, cut = Preview([]byte("éèàçù"), 3)
	if s != "éèà" || !cut {
		t.Fatalf("apercu tronque : %q %v", s, cut)
	}
	if s, _ := Preview([]byte{0xff, 'a'}, 10); s != "�a" {
		t.Fatalf("UTF-8 invalide : %q", s)
	}
}

type diag struct{}

func (diag) Black(x, y int) bool { return x == y }

func itoa(v uint64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
