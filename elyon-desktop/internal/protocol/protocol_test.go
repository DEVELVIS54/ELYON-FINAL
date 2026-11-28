package protocol

import (
    "bytes"
    "encoding/binary"
    "errors"
    "io"
    "sync"
    "testing"
    "time"

    "elyon/internal/crypto"
)

var baseTime = time.UnixMilli(1700000000000)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

var allTypes = []FrameType{
    TypePairAck, TypeClipText, TypeClipRichText,
    TypeFileOffer, TypeFileBlock, TypeFileEnd,
    TypePing, TypeClose,
}

func testKey(b byte) []byte { return bytes.Repeat([]byte{b}, crypto.KeySize) }

// newPair cree un emetteur et un recepteur avec la meme cle et des horloges
// controlees (emetteur a baseTime, recepteur a baseTime + offset).
func newPair(t *testing.T, offset time.Duration) (*Sender, *Receiver, *fakeClock) {
    t.Helper()
    sc := &fakeClock{t: baseTime}
    rc := &fakeClock{t: baseTime.Add(offset)}
    s, err := newSender(testKey(1), sc.Now)
    if err != nil {
        t.Fatal(err)
    }
    r, err := newReceiver(testKey(1), DefaultWindow, rc.Now)
    if err != nil {
        t.Fatal(err)
    }
    return s, r, rc
}

func TestRoundTripAllTypesAndSizes(t *testing.T) {
    s, r, _ := newPair(t, 0)
    sizes := []int{0, 1, 13, 1024, MaxPayload}
    var seq uint64
    for _, ft := range allTypes {
        for _, n := range sizes {
            payload := bytes.Repeat([]byte{0xAB}, n)
            frame, err := s.Seal(ft, payload)
            if err != nil {
                t.Fatalf("type %#x taille %d: %v", ft, n, err)
            }
            if len(frame) != n+FrameOverhead {
                t.Fatalf("taille de trame inattendue: %d", len(frame))
            }
            msg, err := r.Open(frame)
            if err != nil {
                t.Fatalf("type %#x taille %d: %v", ft, n, err)
            }
            seq++
            if msg.Type != ft || msg.Seq != seq || !bytes.Equal(msg.Payload, payload) {
                t.Fatalf("message incoherent (type %#x taille %d)", ft, n)
            }
            if msg.TimestampMs != baseTime.UnixMilli() {
                t.Fatal("horodatage incoherent")
            }
        }
    }
}

func TestHeaderLayout(t *testing.T) {
    if HeaderSize != 24 || FrameOverhead != 24+12+16 {
        t.Fatal("constantes de taille inattendues")
    }
    s, _, _ := newPair(t, 0)
    frame, err := s.Seal(TypeClipText, []byte("abc"))
    if err != nil {
        t.Fatal(err)
    }
    if frame[0] != 0x45 || frame[1] != 0x4C || frame[2] != 1 || frame[3] != 0x10 {
        t.Fatal("magic, version ou type incorrects")
    }
    if binary.BigEndian.Uint64(frame[4:12]) != 1 {
        t.Fatal("seq incorrect")
    }
    if int64(binary.BigEndian.Uint64(frame[12:20])) != baseTime.UnixMilli() {
        t.Fatal("horodatage incorrect")
    }
    if binary.BigEndian.Uint32(frame[20:24]) != 3+crypto.TagSize {
        t.Fatal("longueur incorrecte")
    }
    _, counter, err := crypto.ParseNonce(frame[24:36])
    if err != nil || counter != 1 {
        t.Fatal("le compteur du nonce doit egaler seq")
    }
}

func TestParseHeaderErrors(t *testing.T) {
    good := Header{Type: TypePing, Seq: 1, TimestampMs: 5, Length: crypto.TagSize}
    g := good.AAD()
    if _, err := ParseHeader(g[:]); err != nil {
        t.Fatalf("en-tete valide refuse: %v", err)
    }
    if _, err := ParseHeader(g[:10]); !errors.Is(err, ErrFrameTooShort) {
        t.Fatal("en-tete court accepte")
    }
    b := g
    b[0] = 0
    if _, err := ParseHeader(b[:]); !errors.Is(err, ErrBadMagic) {
        t.Fatal("magic invalide accepte")
    }
    b = g
    b[2] = 9
    if _, err := ParseHeader(b[:]); !errors.Is(err, ErrBadVersion) {
        t.Fatal("version inconnue acceptee")
    }
    b = g
    b[3] = 0xEE
    if _, err := ParseHeader(b[:]); !errors.Is(err, ErrUnknownType) {
        t.Fatal("type inconnu accepte")
    }
}

func TestTamperEveryBit(t *testing.T) {
    s, r, _ := newPair(t, 0)
    frame, _ := s.Seal(TypeClipText, []byte("Bonjour Elyon"))
    for i := range frame {
        for bit := uint(0); bit < 8; bit++ {
            bad := append([]byte(nil), frame...)
            bad[i] ^= 1 << bit
            if _, err := r.Open(bad); err == nil {
                t.Fatalf("trame alteree acceptee (octet %d, bit %d)", i, bit)
            }
        }
    }
    // Les trames forgees n'ont pas fait avancer l'etat : l'originale passe.
    msg, err := r.Open(frame)
    if err != nil || string(msg.Payload) != "Bonjour Elyon" {
        t.Fatalf("la trame originale doit etre acceptee: %v", err)
    }
}

func TestShortAndInconsistentFrames(t *testing.T) {
    s, r, _ := newPair(t, 0)
    frame, _ := s.Seal(TypeClipText, []byte("abc"))
    if _, err := r.Open(frame[:FrameOverhead-1]); !errors.Is(err, ErrFrameTooShort) {
        t.Fatal("trame trop courte acceptee")
    }
    if _, err := r.Open(append(append([]byte(nil), frame...), 0)); !errors.Is(err, ErrBadLength) {
        t.Fatal("octet en trop accepte")
    }
    if _, err := r.Open(frame[:len(frame)-1]); !errors.Is(err, ErrBadLength) {
        t.Fatal("trame tronquee acceptee")
    }
}

func TestReplayRejected(t *testing.T) {
    s, r, _ := newPair(t, 0)
    f1, _ := s.Seal(TypeClipText, []byte("1"))
    f2, _ := s.Seal(TypeClipText, []byte("2"))
    f3, _ := s.Seal(TypeClipText, []byte("3"))

    if _, err := r.Open(f1); err != nil {
        t.Fatal(err)
    }
    if _, err := r.Open(f1); !errors.Is(err, ErrReplay) {
        t.Fatal("rejeu de f1 non detecte")
    }
    if _, err := r.Open(f3); err != nil {
        t.Fatal(err)
    }
    if _, err := r.Open(f2); !errors.Is(err, ErrReplay) {
        t.Fatal("trame hors ordre acceptee")
    }
}

func TestTimestampWindow(t *testing.T) {
    cases := []struct {
        name    string
        offset  time.Duration
        wantErr error
    }{
        {"limite haute", 30 * time.Second, nil},
        {"limite basse", -30 * time.Second, nil},
        {"trop ancienne", 30*time.Second + time.Millisecond, ErrStale},
        {"trop dans le futur", -30*time.Second - time.Millisecond, ErrStale},
    }
    for _, tc := range cases {
        s, r, _ := newPair(t, tc.offset)
        f, _ := s.Seal(TypeClipText, []byte("x"))
        _, err := r.Open(f)
        if !errors.Is(err, tc.wantErr) {
            t.Fatalf("%s: erreur %v, attendu %v", tc.name, err, tc.wantErr)
        }
    }
}

func TestStaleFrameDoesNotAdvanceState(t *testing.T) {
    s, r, rc := newPair(t, 31*time.Second)
    f, _ := s.Seal(TypeClipText, []byte("x"))
    if _, err := r.Open(f); !errors.Is(err, ErrStale) {
        t.Fatal("trame perimee acceptee")
    }
    rc.t = baseTime
    if _, err := r.Open(f); err != nil {
        t.Fatalf("la trame doit passer une fois l'horloge corrigee: %v", err)
    }
}

func TestWrongKeyAndReflection(t *testing.T) {
    sc := &fakeClock{t: baseTime}
    sA, _ := newSender(testKey(1), sc.Now)
    rB, _ := newReceiver(testKey(2), DefaultWindow, sc.Now)
    f, _ := sA.Seal(TypeClipText, []byte("secret"))
    if _, err := rB.Open(f); !errors.Is(err, crypto.ErrAuth) {
        t.Fatal("trame ouverte avec une mauvaise cle (ou une cle d'un autre sens)")
    }
}

func TestSessionMismatch(t *testing.T) {
    sc := &fakeClock{t: baseTime}
    r, _ := newReceiver(testKey(1), DefaultWindow, sc.Now)
    a, _ := newSender(testKey(1), sc.Now)
    fa, _ := a.Seal(TypeClipText, []byte("a"))
    var fb []byte
    for i := 0; i < 10; i++ {
        b, _ := newSender(testKey(1), sc.Now)
        f, _ := b.Seal(TypeClipText, []byte("b"))
        if !bytes.Equal(f[24:28], fa[24:28]) {
            fb = f
            break
        }
    }
    if fb == nil {
        t.Skip("prefixes de session identiques (probabilite negligeable)")
    }
    if _, err := r.Open(fa); err != nil {
        t.Fatal(err)
    }
    if _, err := r.Open(fb); !errors.Is(err, ErrSessionMismatch) {
        t.Fatal("changement de session non detecte")
    }
}

func TestSealRejectsInvalidInput(t *testing.T) {
    s, _, _ := newPair(t, 0)
    if _, err := s.Seal(FrameType(0xEE), nil); !errors.Is(err, ErrUnknownType) {
        t.Fatal("type inconnu accepte")
    }
    if _, err := s.Seal(TypeFileBlock, make([]byte, MaxPayload+1)); !errors.Is(err, ErrFrameTooLarge) {
        t.Fatal("message trop grand accepte")
    }
    f, err := s.Seal(TypePing, nil)
    if err != nil {
        t.Fatal(err)
    }
    if binary.BigEndian.Uint64(f[4:12]) != 1 {
        t.Fatal("un refus ne doit pas consommer de compteur")
    }
}

func TestReadFrameStream(t *testing.T) {
    s, r, _ := newPair(t, 0)
    var buf bytes.Buffer
    for i := 0; i < 3; i++ {
        if err := s.Send(&buf, TypeClipText, []byte{byte('a' + i)}); err != nil {
            t.Fatal(err)
        }
    }
    for i := 0; i < 3; i++ {
        msg, err := r.Receive(&buf)
        if err != nil || msg.Payload[0] != byte('a'+i) {
            t.Fatalf("trame %d: %v", i, err)
        }
    }
    if _, err := r.Receive(&buf); !errors.Is(err, io.EOF) {
        t.Fatalf("fin de flux attendue, obtenu %v", err)
    }
}

func TestReadFrameTruncated(t *testing.T) {
    s, _, _ := newPair(t, 0)
    f, _ := s.Seal(TypeClipText, []byte("abc"))
    if _, err := ReadFrame(bytes.NewReader(f[:len(f)-1])); !errors.Is(err, io.ErrUnexpectedEOF) {
        t.Fatalf("corps tronque: %v", err)
    }
    if _, err := ReadFrame(bytes.NewReader(f[:10])); !errors.Is(err, io.ErrUnexpectedEOF) {
        t.Fatalf("en-tete tronque: %v", err)
    }
}

func TestReadFrameRejectsBadLengthBeforeAllocating(t *testing.T) {
    huge := Header{Type: TypeFileBlock, Seq: 1, Length: MaxCiphertext + 1}.AAD()
    if _, err := ReadFrame(bytes.NewReader(huge[:])); !errors.Is(err, ErrFrameTooLarge) {
        t.Fatalf("longueur excessive acceptee: %v", err)
    }
    tiny := Header{Type: TypeFileBlock, Seq: 1, Length: 5}.AAD()
    if _, err := ReadFrame(bytes.NewReader(tiny[:])); !errors.Is(err, ErrBadLength) {
        t.Fatalf("longueur inferieure au tag acceptee: %v", err)
    }
}

func TestConcurrentSendKeepsOrder(t *testing.T) {
    s, r, _ := newPair(t, 0)
    var buf bytes.Buffer
    var wg sync.WaitGroup
    const workers, perWorker = 8, 50
    for w := 0; w < workers; w++ {
        wg.Add(1)
        go func() {
            defer wg.Done()
            for i := 0; i < perWorker; i++ {
                if err := s.Send(&buf, TypeClipText, []byte("x")); err != nil {
                    t.Error(err)
                    return
                }
            }
        }()
    }
    wg.Wait()
    for i := 0; i < workers*perWorker; i++ {
        if _, err := r.Receive(&buf); err != nil {
            t.Fatalf("trame %d refusee: %v", i, err)
        }
    }
}