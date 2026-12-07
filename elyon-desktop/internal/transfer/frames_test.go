package transfer

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrameVectors(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "testvectors", "transfer-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		ID     string `json:"id"`
		Frames []struct {
			Name      string `json:"name"`
			FrameType int    `json:"frame_type"`
			Size      int64  `json:"size"`
			FileName  string `json:"file_name"`
			Offset    int64  `json:"offset"`
			Data      string `json:"data"`
			SHA256    string `json:"sha256"`
			Reason    int    `json:"reason"`
			Payload   string `json:"payload"`
		} `json:"frames"`
	}
	if err := json.Unmarshal(data, &v); err != nil || len(v.Frames) == 0 {
		t.Fatal("vecteurs illisibles", err)
	}
	var id ID
	raw, _ := hex.DecodeString(v.ID)
	copy(id[:], raw)
	for _, f := range v.Frames {
		var got []byte
		switch f.FrameType {
		case 0x20:
			got, err = EncodeOffer(Offer{ID: id, Size: f.Size, Name: f.FileName})
			o, perr := ParseOffer(got)
			if perr != nil || o.ID != id || o.Size != f.Size || o.Name != f.FileName {
				t.Fatalf("%s : relecture", f.Name)
			}
		case 0x21:
			d, _ := hex.DecodeString(f.Data)
			got, err = EncodeBlock(id, f.Offset, d)
		case 0x22:
			var sum [32]byte
			s, _ := hex.DecodeString(f.SHA256)
			copy(sum[:], s)
			got = EncodeEnd(id, sum)
		case 0x23:
			got = EncodeID(id)
		case 0x24:
			got = EncodeCancel(id, Reason(f.Reason))
		}
		if err != nil || hex.EncodeToString(got) != f.Payload {
			t.Fatalf("%s : %x, attendu %s (%v)", f.Name, got, f.Payload, err)
		}
	}
}

func TestParseRejects(t *testing.T) {
	var id ID
	good, _ := EncodeOffer(Offer{ID: id, Size: 1, Name: "a"})
	bad := [][]byte{
		good[:len(good)-1],
		append(append([]byte(nil), good...), 'b'),
		append([]byte(nil), good[:IDSize+10]...),
	}
	big := append([]byte(nil), good...)
	big[IDSize] = 0xff // taille enorme
	bad = append(bad, big)
	inv := append([]byte(nil), good...)
	inv[len(inv)-1] = 0xff // UTF-8 invalide
	bad = append(bad, inv)
	for i, p := range bad {
		if _, err := ParseOffer(p); !errors.Is(err, ErrBadFrame) {
			t.Errorf("offre %d acceptee", i)
		}
	}
	if _, err := EncodeOffer(Offer{Name: strings.Repeat("a", 256)}); err == nil {
		t.Error("nom trop long accepte")
	}
	if _, err := EncodeOffer(Offer{Name: "a", Size: -1}); err == nil {
		t.Error("taille negative acceptee")
	}
	if _, _, _, err := ParseBlock(make([]byte, IDSize+8)); err == nil {
		t.Error("bloc vide accepte")
	}
	if _, _, _, err := ParseBlock(make([]byte, IDSize+8+MaxBlockSize+1)); err == nil {
		t.Error("bloc trop grand accepte")
	}
	if _, err := EncodeBlock(id, 0, nil); err == nil {
		t.Error("bloc vide encode")
	}
	if _, _, err := ParseEnd(make([]byte, 47)); err == nil {
		t.Error("fin courte acceptee")
	}
	if _, _, err := ParseCancel(make([]byte, 16)); err == nil {
		t.Error("annulation courte acceptee")
	}
	if _, err := ParseID(make([]byte, 17)); err == nil {
		t.Error("acceptation longue acceptee")
	}
}

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		"photo.jpg":             "photo.jpg",
		"../../Windows/win.ini": "win.ini",
		`C:\Users\x\secret.txt`: "secret.txt",
		"a<b>c:d\"e|f?g*h.txt":  "a_b_c_d_e_f_g_h.txt",
		"fin. . ":               "fin",
		"...":                   "fichier",
		"":                      "fichier",
		".bashrc":               "bashrc",
		"CON":                   "_CON",
		"con.txt":               "_con.txt",
		"LPT1.log":              "_LPT1.log",
		"COM10.txt":             "COM10.txt",
		"nul .txt":              "_nul .txt",
		"tab\tnl\n.txt":         "tab_nl_.txt",
		"été 漢字.png":            "été 漢字.png",
		"bad\xff.txt":           "bad_.txt",
	}
	for in, want := range cases {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, attendu %q", in, got, want)
		}
	}
	long := SafeName(strings.Repeat("é", 200))
	if len(long) > MaxNameBytes || !strings.HasPrefix(long, "é") || strings.ContainsRune(long, '\uFFFD') {
		t.Errorf("nom long : %d octets", len(long))
	}
}
