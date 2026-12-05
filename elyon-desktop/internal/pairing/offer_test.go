package pairing

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

type uriVectors struct {
	Valid []struct {
		Name         string `json:"name"`
		URI          string `json:"uri"`
		CanonicalURI string `json:"canonical_uri"`
		IP           string `json:"ip"`
		Port         int    `json:"port"`
		UUID         string `json:"uuid"`
		KeyHex       string `json:"key_hex"`
		TokenHex     string `json:"token_hex"`
	} `json:"valid"`
	Invalid []struct {
		Name string `json:"name"`
		URI  string `json:"uri"`
	} `json:"invalid"`
}

func goldenOffer() Offer {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	token := make([]byte, 16)
	for i := range token {
		token[i] = byte(0xa0 + i)
	}
	return Offer{IP: "192.168.43.1", Port: 41234, DeviceUUID: "123e4567-e89b-12d3-a456-426614174000", Key: key, Token: token}
}

// Ces vecteurs sont partages avec la version Android.
func TestURIVectors(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "testvectors", "pairing-uri-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v uriVectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Valid) == 0 || len(v.Invalid) == 0 {
		t.Fatal("vecteurs absents")
	}
	for _, c := range v.Valid {
		o, err := ParseURI(c.URI)
		if err != nil {
			t.Errorf("%s: refusee: %v", c.Name, err)
			continue
		}
		key, _ := hex.DecodeString(c.KeyHex)
		token, _ := hex.DecodeString(c.TokenHex)
		if o.IP != c.IP || o.Port != c.Port || o.DeviceUUID != c.UUID || hex.EncodeToString(o.Key) != hex.EncodeToString(key) || hex.EncodeToString(o.Token) != hex.EncodeToString(token) {
			t.Errorf("%s: champs incorrects: %+v", c.Name, o)
		}
		if uri, err := o.URI(); err != nil || uri != c.CanonicalURI {
			t.Errorf("%s: re-encodage %q (%v), attendu %q", c.Name, uri, err, c.CanonicalURI)
		}
	}
	for _, c := range v.Invalid {
		if _, err := ParseURI(c.URI); !errors.Is(err, ErrInvalidURI) {
			t.Errorf("%s: aurait du etre refusee (%v)", c.Name, err)
		}
	}
}

func TestGoldenURI(t *testing.T) {
	uri, err := goldenOffer().URI()
	if err != nil || uri != goldenURI {
		t.Fatalf("URI de reference differente:\n%s\n%v", uri, err)
	}
}

func TestOfferValidate(t *testing.T) {
	cases := map[string]func(*Offer){
		"ip vide":       func(o *Offer) { o.IP = "" },
		"ip invalide":   func(o *Offer) { o.IP = "999.1.1.1" },
		"port 80":       func(o *Offer) { o.Port = 80 },
		"port 65536":    func(o *Offer) { o.Port = 65536 },
		"uuid invalide": func(o *Offer) { o.DeviceUUID = "pas-un-uuid" },
		"cle courte":    func(o *Offer) { o.Key = o.Key[:31] },
		"cle longue":    func(o *Offer) { o.Key = append(o.Key, 0) },
		"jeton court":   func(o *Offer) { o.Token = o.Token[:15] },
		"jeton absent":  func(o *Offer) { o.Token = nil },
		"cle absente":   func(o *Offer) { o.Key = nil },
	}
	for name, mutate := range cases {
		o := goldenOffer()
		mutate(&o)
		if err := o.Validate(); !errors.Is(err, ErrInvalidURI) {
			t.Errorf("%s: aurait du etre refuse (%v)", name, err)
		}
		if _, err := o.URI(); err == nil {
			t.Errorf("%s: URI() doit refuser une offre invalide", name)
		}
	}
	if err := goldenOffer().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestURIRoundTripRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for i := 0; i < 100; i++ {
		uuid, _ := NewUUID()
		o := Offer{
			IP:         []string{"10.0.0.1", "192.168.1.77", "172.16.5.9", "169.254.1.2", "::1", "fe80::1234"}[rng.Intn(6)],
			Port:       minPort + rng.Intn(maxPort-minPort+1),
			DeviceUUID: uuid,
			Key:        make([]byte, 32),
			Token:      make([]byte, 16),
		}
		rng.Read(o.Key)
		rng.Read(o.Token)
		uri, err := o.URI()
		if err != nil {
			t.Fatal(err)
		}
		back, err := ParseURI(uri)
		if err != nil {
			t.Fatalf("%s: %v", uri, err)
		}
		if back.IP != o.IP || back.Port != o.Port || back.DeviceUUID != o.DeviceUUID || string(back.Key) != string(o.Key) || string(back.Token) != string(o.Token) {
			t.Fatalf("aller-retour incorrect pour %s", uri)
		}
		if i%10 == 0 {
			if q, err := EncodeQR([]byte(uri)); err != nil || q.Version > 10 {
				t.Fatalf("l'URI doit tenir dans un QR code: %v", err)
			}
		}
	}
}

func TestIPNormalization(t *testing.T) {
	o := goldenOffer()
	o.IP = "FE80:0:0:0:0:0:0:1"
	uri, err := o.URI()
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseURI(uri)
	if err != nil || back.IP != "fe80::1" {
		t.Fatalf("IPv6 non normalisee: %q %v", back.IP, err)
	}
}

func TestParseURIMutationsNeverPanicAndStayCanonical(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for i := 0; i < 3000; i++ {
		b := []byte(goldenURI)
		for k := 0; k < 1+rng.Intn(3); k++ {
			pos := rng.Intn(len(b))
			switch rng.Intn(3) {
			case 0:
				b = append(b[:pos], b[pos+1:]...)
			case 1:
				b[pos] = byte(rng.Intn(256))
			default:
				b = append(b[:pos], append([]byte{byte(rng.Intn(256))}, b[pos:]...)...)
			}
		}
		o, err := ParseURI(string(b))
		if err != nil {
			if !errors.Is(err, ErrInvalidURI) {
				t.Fatalf("erreur inattendue: %v", err)
			}
			continue
		}
		uri, err := o.URI()
		if err != nil {
			t.Fatalf("une URI acceptee doit se re-encoder: %v", err)
		}
		again, err := ParseURI(uri)
		if err != nil || again.IP != o.IP || again.Port != o.Port || again.DeviceUUID != o.DeviceUUID || string(again.Key) != string(o.Key) || string(again.Token) != string(o.Token) {
			t.Fatalf("re-encodage non stable pour %q", b)
		}
	}
}

func FuzzParseURI(f *testing.F) {
	f.Add(goldenURI)
	f.Add("elyon://pair?v=1")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		o, err := ParseURI(s)
		if err != nil {
			return
		}
		uri, err := o.URI()
		if err != nil {
			t.Fatalf("une URI acceptee doit se re-encoder: %v", err)
		}
		if _, err := ParseURI(uri); err != nil {
			t.Fatalf("le re-encodage doit etre accepte: %v", err)
		}
	})
}
