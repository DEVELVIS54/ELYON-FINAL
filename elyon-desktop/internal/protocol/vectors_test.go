package protocol

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"elyon/internal/crypto"
)

type frameVectors struct {
	Key    string `json:"key"`
	Frames []struct {
		Name        string `json:"name"`
		Nonce       string `json:"nonce"`
		FrameType   uint8  `json:"frame_type"`
		Seq         uint64 `json:"seq"`
		TimestampMs int64  `json:"timestamp_ms"`
		Payload     string `json:"payload"`
		Frame       string `json:"frame"`
	} `json:"frames"`
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("hex invalide: %v", err)
	}
	return b
}

// Ces vecteurs sont partages avec la version Kotlin : memes octets attendus.
func TestFrameVectors(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "testvectors", "frame-vectors.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("lecture des vecteurs: %v", err)
	}
	var v frameVectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("JSON des vecteurs: %v", err)
	}
	if len(v.Frames) == 0 {
		t.Fatal("aucun vecteur charge")
	}
	key := mustHex(t, v.Key)
	aead, err := crypto.NewAEAD(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range v.Frames {
		var nonce [crypto.NonceSize]byte
		copy(nonce[:], mustHex(t, f.Nonce))
		payload := mustHex(t, f.Payload)
		want := mustHex(t, f.Frame)

		got, err := sealFrame(aead, nonce, FrameType(f.FrameType), f.Seq, f.TimestampMs, payload)
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("%s: trame differente du vecteur attendu", f.Name)
		}

		clock := &fakeClock{t: time.UnixMilli(f.TimestampMs)}
		r, err := newReceiver(key, DefaultWindow, clock.Now)
		if err != nil {
			t.Fatal(err)
		}
		msg, err := r.Open(want)
		if err != nil {
			t.Fatalf("%s: ouverture du vecteur en echec: %v", f.Name, err)
		}
		if msg.Seq != f.Seq || msg.TimestampMs != f.TimestampMs || !bytes.Equal(msg.Payload, payload) {
			t.Fatalf("%s: contenu dechiffre incorrect", f.Name)
		}
	}
}
