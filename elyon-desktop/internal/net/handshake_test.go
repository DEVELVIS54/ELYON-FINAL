package net

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"elyon/internal/crypto"
)

func TestHelloLayout(t *testing.T) {
	var salt [HalfSaltSize]byte
	for i := range salt {
		salt[i] = byte(0xa0 + i)
	}
	b, err := Hello{Code: byte(ModePair), UUID: "9B2C1D3E-4F56-4A78-8B9C-0D1E2F3A4B5C", Salt: salt}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	want, _ := hex.DecodeString("45480101" + "9b2c1d3e4f564a788b9c0d1e2f3a4b5c" + "a0a1a2a3a4a5a6a7a8a9aaabacadaeaf")
	if !bytes.Equal(b[:], want) {
		t.Fatalf("disposition incorrecte:\n%x\n%x", b, want)
	}
	h, err := ParseHello(b[:])
	if err != nil || h.Code != 1 || h.UUID != phoneUUID || h.Salt != salt {
		t.Fatalf("aller-retour incorrect: %+v %v", h, err)
	}
}

func TestParseHelloRejects(t *testing.T) {
	good, _ := Hello{Code: 2, UUID: phoneUUID}.Encode()
	cases := map[string][]byte{
		"vide":    nil,
		"court":   good[:35],
		"long":    append(good[:], 0),
		"magic":   append([]byte{0x45, 0x4C}, good[2:]...), // une trame chiffree n'est pas un HELLO
		"version": append([]byte{0x45, 0x48, 2}, good[3:]...),
	}
	for name, b := range cases {
		if _, err := ParseHello(b); !errors.Is(err, ErrBadHello) {
			t.Errorf("%s : ErrBadHello attendu, obtenu %v", name, err)
		}
	}
	for _, bad := range []string{"", "123e4567e89b12d3a456426614174000", "123e4567-e89b-12d3-a456-42661417400g", "123e4567-e89b-12d3-a456_426614174000"} {
		if _, err := (Hello{UUID: bad}).Encode(); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("UUID %q accepte", bad)
		}
	}
}

func TestPairAckPayload(t *testing.T) {
	tok := bytes.Repeat([]byte{7}, 16)
	p, err := EncodePairAck(tok, phoneUUID)
	if err != nil || len(p) != 32 {
		t.Fatal(err)
	}
	gotTok, gotID, err := ParsePairAck(p)
	if err != nil || !bytes.Equal(gotTok, tok) || gotID != phoneUUID {
		t.Fatal("aller-retour PAIR_ACK incorrect")
	}
	if _, _, err := ParsePairAck(p[:31]); err == nil {
		t.Fatal("PAIR_ACK tronque accepte")
	}
	if _, err := EncodePairAck(tok[:15], phoneUUID); err == nil {
		t.Fatal("jeton de 15 octets accepte")
	}
}

type netVectors struct {
	KMaster string `json:"k_master"`
	PCUUID  string `json:"pc_uuid"`
	PhoneID string `json:"phone_uuid"`
	Token   string `json:"token"`
	SaltPh  string `json:"phone_half_salt"`
	SaltPC  string `json:"pc_half_salt"`
	Hellos  []struct {
		Name  string `json:"name"`
		Code  int    `json:"code"`
		UUID  string `json:"uuid"`
		Salt  string `json:"salt"`
		Bytes string `json:"bytes"`
	} `json:"hellos"`
	SessionSalt string `json:"session_salt"`
	PCToAndroid string `json:"key_pc_to_android"`
	AndroidToPC string `json:"key_android_to_pc"`
	PairAck     string `json:"pair_ack_payload"`
	MDNSID      string `json:"mdns_id"`
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestHandshakeVectors verifie les vecteurs partages avec Android.
func TestHandshakeVectors(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "testvectors", "net-handshake-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v netVectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Hellos) == 0 {
		t.Fatal("aucun HELLO dans les vecteurs")
	}
	for _, h := range v.Hellos {
		var salt [HalfSaltSize]byte
		copy(salt[:], mustHex(t, h.Salt))
		b, err := Hello{Code: byte(h.Code), UUID: h.UUID, Salt: salt}.Encode()
		if err != nil || hex.EncodeToString(b[:]) != h.Bytes {
			t.Fatalf("%s : octets differents", h.Name)
		}
		p, err := ParseHello(mustHex(t, h.Bytes))
		if err != nil || int(p.Code) != h.Code || p.UUID != h.UUID || p.Salt != salt {
			t.Fatalf("%s : decodage different", h.Name)
		}
	}
	var sp, sc [HalfSaltSize]byte
	copy(sp[:], mustHex(t, v.SaltPh))
	copy(sc[:], mustHex(t, v.SaltPC))
	salt := SessionSaltOf(sp, sc)
	if hex.EncodeToString(salt) != v.SessionSalt {
		t.Fatal("sel de session different")
	}
	keys, err := crypto.DeriveSessionKeys(mustHex(t, v.KMaster), salt)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(keys.PCToAndroid) != v.PCToAndroid || hex.EncodeToString(keys.AndroidToPC) != v.AndroidToPC {
		t.Fatal("cles de session differentes")
	}
	ack, _ := EncodePairAck(mustHex(t, v.Token), v.PhoneID)
	if hex.EncodeToString(ack) != v.PairAck {
		t.Fatal("PAIR_ACK different")
	}
	if id, _ := MDNSID(v.PCUUID); id != v.MDNSID {
		t.Fatal("identifiant mDNS different")
	}
}
