package crypto

import (
    "bytes"
    "encoding/hex"
    "encoding/json"
    "errors"
    "math"
    "os"
    "path/filepath"
    "testing"
)

type vectorFile struct {
    AESGCM []struct {
        Name       string `json:"name"`
        Key        string `json:"key"`
        Nonce      string `json:"nonce"`
        AAD        string `json:"aad"`
        Plaintext  string `json:"plaintext"`
        Ciphertext string `json:"ciphertext"`
        Tag        string `json:"tag"`
    } `json:"aes256gcm"`
    HKDF []struct {
        Name   string `json:"name"`
        IKM    string `json:"ikm"`
        Salt   string `json:"salt"`
        Info   string `json:"info"`
        Length int    `json:"length"`
        OKM    string `json:"okm"`
    } `json:"hkdf_sha256"`
}

func mustHex(t *testing.T, s string) []byte {
    t.Helper()
    b, err := hex.DecodeString(s)
    if err != nil {
        t.Fatalf("hex invalide: %v", err)
    }
    return b
}

func loadVectors(t *testing.T) vectorFile {
    t.Helper()
    path := filepath.Join("..", "..", "..", "docs", "testvectors", "aes-gcm-vectors.json")
    data, err := os.ReadFile(path)
    if err != nil {
        t.Fatalf("lecture des vecteurs: %v", err)
    }
    var v vectorFile
    if err := json.Unmarshal(data, &v); err != nil {
        t.Fatalf("JSON des vecteurs: %v", err)
    }
    return v
}

func newTestAEAD(t *testing.T) *AEAD {
    t.Helper()
    a, err := NewAEAD(bytes.Repeat([]byte{7}, KeySize))
    if err != nil {
        t.Fatal(err)
    }
    return a
}

func TestAESGCMKnownAnswer(t *testing.T) {
    v := loadVectors(t)
    if len(v.AESGCM) == 0 {
        t.Fatal("aucun vecteur AES-GCM charge")
    }
    for _, tc := range v.AESGCM {
        aead, err := NewAEAD(mustHex(t, tc.Key))
        if err != nil {
            t.Fatal(err)
        }
        nonce := mustHex(t, tc.Nonce)
        aad := mustHex(t, tc.AAD)
        pt := mustHex(t, tc.Plaintext)
        want := append(mustHex(t, tc.Ciphertext), mustHex(t, tc.Tag)...)

        got, err := aead.Seal(nonce, pt, aad)
        if err != nil {
            t.Fatal(err)
        }
        if !bytes.Equal(got, want) {
            t.Fatalf("%s: chiffrement different du vecteur attendu", tc.Name)
        }
        back, err := aead.Open(nonce, want, aad)
        if err != nil || !bytes.Equal(back, pt) {
            t.Fatalf("%s: dechiffrement du vecteur en echec", tc.Name)
        }
    }
}

func TestHKDFKnownAnswer(t *testing.T) {
    v := loadVectors(t)
    if len(v.HKDF) == 0 {
        t.Fatal("aucun vecteur HKDF charge")
    }
    for _, tc := range v.HKDF {
        got, err := HKDF(mustHex(t, tc.IKM), mustHex(t, tc.Salt), mustHex(t, tc.Info), tc.Length)
        if err != nil {
            t.Fatal(err)
        }
        if !bytes.Equal(got, mustHex(t, tc.OKM)) {
            t.Fatalf("%s: OKM different du vecteur RFC 5869", tc.Name)
        }
    }
}

func TestSealOpenRoundTrip(t *testing.T) {
    aead := newTestAEAD(t)
    nonce := make([]byte, NonceSize)
    aad := []byte("entete")
    msg := []byte("Bonjour Elyon")

    ct, err := aead.Seal(nonce, msg, aad)
    if err != nil {
        t.Fatal(err)
    }
    if len(ct) != len(msg)+TagSize {
        t.Fatalf("taille inattendue: %d", len(ct))
    }
    back, err := aead.Open(nonce, ct, aad)
    if err != nil || !bytes.Equal(back, msg) {
        t.Fatalf("aller-retour en echec: %v", err)
    }
}

func TestOpenRejectsTampering(t *testing.T) {
    aead := newTestAEAD(t)
    nonce := make([]byte, NonceSize)
    aad := []byte("entete")
    ct, _ := aead.Seal(nonce, []byte("secret"), aad)

    bad := append([]byte(nil), ct...)
    bad[0] ^= 0x01
    if _, err := aead.Open(nonce, bad, aad); !errors.Is(err, ErrAuth) {
        t.Fatal("texte chiffre altere accepte")
    }
    if _, err := aead.Open(nonce, ct, []byte("autre")); !errors.Is(err, ErrAuth) {
        t.Fatal("AAD altere accepte")
    }
    wrongNonce := make([]byte, NonceSize)
    wrongNonce[0] = 1
    if _, err := aead.Open(wrongNonce, ct, aad); !errors.Is(err, ErrAuth) {
        t.Fatal("mauvais nonce accepte")
    }
    other, _ := NewAEAD(bytes.Repeat([]byte{9}, KeySize))
    if _, err := other.Open(nonce, ct, aad); !errors.Is(err, ErrAuth) {
        t.Fatal("mauvaise cle acceptee")
    }
    if _, err := aead.Open(nonce, []byte{1, 2}, aad); !errors.Is(err, ErrAuth) {
        t.Fatal("trame trop courte acceptee")
    }
}

func TestInvalidSizes(t *testing.T) {
    if _, err := NewAEAD(make([]byte, 16)); !errors.Is(err, ErrKeySize) {
        t.Fatal("cle de 16 octets acceptee")
    }
    aead := newTestAEAD(t)
    if _, err := aead.Seal(make([]byte, 8), []byte("x"), nil); !errors.Is(err, ErrNonceSize) {
        t.Fatal("nonce de 8 octets accepte")
    }
}

func TestNonceGenerator(t *testing.T) {
    g, err := NewNonceGenerator()
    if err != nil {
        t.Fatal(err)
    }
    seen := make(map[[NonceSize]byte]bool)
    var last uint64
    var firstPrefix [4]byte
    for i := 0; i < 10000; i++ {
        n, c, err := g.Next()
        if err != nil {
            t.Fatal(err)
        }
        if c <= last {
            t.Fatalf("compteur non monotone: %d apres %d", c, last)
        }
        last = c
        if seen[n] {
            t.Fatal("nonce duplique")
        }
        seen[n] = true

        prefix, counter, err := ParseNonce(n[:])
        if err != nil || counter != c {
            t.Fatal("ParseNonce incoherent")
        }
        if i == 0 {
            firstPrefix = prefix
        } else if prefix != firstPrefix {
            t.Fatal("le prefixe de session a change")
        }
    }
    if _, _, err := ParseNonce([]byte{1, 2, 3}); !errors.Is(err, ErrNonceFormat) {
        t.Fatal("nonce de 3 octets accepte")
    }
}

func TestNonceExhaustion(t *testing.T) {
    g, _ := NewNonceGenerator()
    g.counter.Store(math.MaxUint64 - 1)
    if _, c, err := g.Next(); err != nil || c != math.MaxUint64 {
        t.Fatalf("dernier nonce valide refuse: %v", err)
    }
    if _, _, err := g.Next(); !errors.Is(err, ErrNonceExhausted) {
        t.Fatal("epuisement non detecte")
    }
    if _, _, err := g.Next(); !errors.Is(err, ErrNonceExhausted) {
        t.Fatal("le compteur ne doit jamais repartir de zero")
    }
}

func TestDeriveSessionKeys(t *testing.T) {
    km := bytes.Repeat([]byte{1}, KeySize)
    salt := bytes.Repeat([]byte{2}, SaltSize)

    a, err := DeriveSessionKeys(km, salt)
    if err != nil {
        t.Fatal(err)
    }
    b, _ := DeriveSessionKeys(km, salt)
    if !bytes.Equal(a.PCToAndroid, b.PCToAndroid) || !bytes.Equal(a.AndroidToPC, b.AndroidToPC) {
        t.Fatal("la derivation doit etre deterministe")
    }
    if bytes.Equal(a.PCToAndroid, a.AndroidToPC) {
        t.Fatal("les deux directions doivent avoir des cles differentes")
    }
    c, _ := DeriveSessionKeys(km, bytes.Repeat([]byte{3}, SaltSize))
    if bytes.Equal(a.PCToAndroid, c.PCToAndroid) {
        t.Fatal("un sel different doit donner des cles differentes")
    }
    if _, err := DeriveSessionKeys(km, salt[:8]); !errors.Is(err, ErrSaltSize) {
        t.Fatal("sel trop court accepte")
    }
    if _, err := DeriveSessionKeys(km[:16], salt); !errors.Is(err, ErrKeySize) {
        t.Fatal("K_master trop courte acceptee")
    }

    a.Zeroize()
    if !bytes.Equal(a.PCToAndroid, make([]byte, KeySize)) || !bytes.Equal(a.AndroidToPC, make([]byte, KeySize)) {
        t.Fatal("Zeroize n'a pas efface les cles")
    }
}

func TestGenerators(t *testing.T) {
    k1, err := GenerateKey()
    if err != nil || len(k1) != KeySize {
        t.Fatal("GenerateKey invalide")
    }
    k2, _ := GenerateKey()
    if bytes.Equal(k1, k2) {
        t.Fatal("deux cles identiques")
    }
    s, err := GenerateSalt()
    if err != nil || len(s) != SaltSize {
        t.Fatal("GenerateSalt invalide")
    }
}

func TestZeroize(t *testing.T) {
    b := []byte{1, 2, 3, 4}
    Zeroize(b)
    if !bytes.Equal(b, []byte{0, 0, 0, 0}) {
        t.Fatal("Zeroize incomplet")
    }
}