package clipboard

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPayloadRoundTrip(t *testing.T) {
	cases := []struct {
		text, html string
		rich       bool
	}{
		{"Bonjour Elyon", "", false},
		{"gras", "<b>gras</b>", true},
		{"", "<i>seul</i>", true},
		{"é漢😀", "<p>é漢😀</p>", true},
	}
	for _, c := range cases {
		p, rich, err := EncodePayload([]byte(c.text), []byte(c.html))
		if err != nil || rich != c.rich {
			t.Fatalf("%q : %v", c.text, err)
		}
		text, html, err := DecodePayload(rich, p)
		if err != nil || string(text) != c.text || string(html) != c.html {
			t.Fatalf("%q : aller-retour incorrect", c.text)
		}
	}
}

func TestPayloadRejects(t *testing.T) {
	if _, _, err := EncodePayload(nil, nil); !errors.Is(err, ErrBadPayload) {
		t.Fatal("contenu vide accepte")
	}
	if _, _, err := EncodePayload([]byte{0xff}, nil); !errors.Is(err, ErrBadPayload) {
		t.Fatal("UTF-8 invalide accepte")
	}
	if _, _, err := EncodePayload(make([]byte, MaxTextBytes+1), nil); !errors.Is(err, ErrBadPayload) {
		t.Fatal("texte trop long accepte")
	}
	bad := map[string]struct {
		rich bool
		p    []byte
	}{
		"texte vide":           {false, nil},
		"texte invalide":       {false, []byte{0xc3}},
		"riche trop court":     {true, []byte{0, 0, 0}},
		"longueur depassee":    {true, []byte{0, 0, 0, 9, 'a'}},
		"longueur enorme":      {true, []byte{0xff, 0xff, 0xff, 0xff, 'a'}},
		"HTML absent":          {true, []byte{0, 0, 0, 1, 'a'}},
		"texte riche invalide": {true, []byte{0, 0, 0, 1, 0xff, '<'}},
	}
	for name, c := range bad {
		if _, _, err := DecodePayload(c.rich, c.p); !errors.Is(err, ErrBadPayload) {
			t.Errorf("%s : accepte", name)
		}
	}
}

// TestPayloadVectors verifie les vecteurs partages avec Android.
func TestPayloadVectors(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "testvectors", "clip-payload-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Payloads []struct {
			Name      string `json:"name"`
			FrameType int    `json:"frame_type"`
			Text      string `json:"text"`
			HTML      string `json:"html"`
			Payload   string `json:"payload"`
		} `json:"payloads"`
	}
	if err := json.Unmarshal(data, &v); err != nil || len(v.Payloads) == 0 {
		t.Fatal("vecteurs illisibles", err)
	}
	for _, c := range v.Payloads {
		p, rich, err := EncodePayload([]byte(c.Text), []byte(c.HTML))
		if err != nil || hex.EncodeToString(p) != c.Payload || rich != (c.FrameType == 0x11) {
			t.Fatalf("%s : encodage different", c.Name)
		}
		raw, _ := hex.DecodeString(c.Payload)
		text, html, err := DecodePayload(rich, raw)
		if err != nil || !bytes.Equal(text, []byte(c.Text)) || !bytes.Equal(html, []byte(c.HTML)) {
			t.Fatalf("%s : decodage different", c.Name)
		}
	}
}
