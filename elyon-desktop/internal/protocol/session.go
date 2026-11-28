package protocol

import (
    "io"
    "sync"
    "time"

    "elyon/internal/crypto"
)

// Message est le contenu dechiffre d'une trame.
type Message struct {
    Type        FrameType
    Seq         uint64
    TimestampMs int64
    Payload     []byte
}

// sealFrame assemble et chiffre une trame avec un nonce impose.
func sealFrame(aead *crypto.AEAD, nonce [crypto.NonceSize]byte, t FrameType, seq uint64, tsMs int64, payload []byte) ([]byte, error) {
    if !t.Valid() {
        return nil, ErrUnknownType
    }
    if len(payload) > MaxPayload {
        return nil, ErrFrameTooLarge
    }
    h := Header{Type: t, Seq: seq, TimestampMs: tsMs, Length: uint32(len(payload) + crypto.TagSize)}
    aad := h.AAD()
    ct, err := aead.Seal(nonce[:], payload, aad[:])
    if err != nil {
        return nil, err
    }
    frame := make([]byte, 0, HeaderSize+crypto.NonceSize+len(ct))
    frame = append(frame, aad[:]...)
    frame = append(frame, nonce[:]...)
    frame = append(frame, ct...)
    return frame, nil
}

// Sender chiffre les trames d'un sens de communication (une cle par sens).
// Un verrou garantit que l'ordre des seq correspond a l'ordre d'ecriture.
type Sender struct {
    mu     sync.Mutex
    aead   *crypto.AEAD
    nonces *crypto.NonceGenerator
    now    func() time.Time
}

// NewSender cree un emetteur a partir de la cle du sens (32 octets).
func NewSender(key []byte) (*Sender, error) {
    return newSender(key, nil)
}

func newSender(key []byte, now func() time.Time) (*Sender, error) {
    aead, err := crypto.NewAEAD(key)
    if err != nil {
        return nil, err
    }
    g, err := crypto.NewNonceGenerator()
    if err != nil {
        return nil, err
    }
    if now == nil {
        now = time.Now
    }
    return &Sender{aead: aead, nonces: g, now: now}, nil
}

func (s *Sender) sealLocked(t FrameType, payload []byte) ([]byte, error) {
    if !t.Valid() {
        return nil, ErrUnknownType
    }
    if len(payload) > MaxPayload {
        return nil, ErrFrameTooLarge
    }
    nonce, counter, err := s.nonces.Next()
    if err != nil {
        return nil, err
    }
    return sealFrame(s.aead, nonce, t, counter, s.now().UnixMilli(), payload)
}

// Seal produit une trame chiffree.
func (s *Sender) Seal(t FrameType, payload []byte) ([]byte, error) {
    s.mu.Lock()
    defer s.mu.Unlock()
    return s.sealLocked(t, payload)
}

// Send chiffre puis ecrit la trame sous le meme verrou, ce qui garantit
// l'ordre des seq meme avec plusieurs goroutines.
func (s *Sender) Send(w io.Writer, t FrameType, payload []byte) error {
    s.mu.Lock()
    defer s.mu.Unlock()
    frame, err := s.sealLocked(t, payload)
    if err != nil {
        return err
    }
    _, err = w.Write(frame)
    return err
}

// Receiver verifie et dechiffre les trames d'un sens de communication.
type Receiver struct {
    mu    sync.Mutex
    aead  *crypto.AEAD
    guard *ReplayGuard
}

// NewReceiver cree un recepteur (fenetre anti-rejeu : DefaultWindow).
func NewReceiver(key []byte) (*Receiver, error) {
    return newReceiver(key, DefaultWindow, nil)
}

func newReceiver(key []byte, window time.Duration, now func() time.Time) (*Receiver, error) {
    aead, err := crypto.NewAEAD(key)
    if err != nil {
        return nil, err
    }
    return &Receiver{aead: aead, guard: NewReplayGuard(window, now)}, nil
}

// Open verifie une trame complete. Ordre des controles : structure, coherence
// seq/nonce, authentification AES-GCM, puis fraicheur et ordre. L'etat anti-rejeu
// n'avance qu'apres une authentification reussie : une trame forgee ne peut
// pas le perturber.
func (r *Receiver) Open(frame []byte) (*Message, error) {
    r.mu.Lock()
    defer r.mu.Unlock()

    if len(frame) < FrameOverhead {
        return nil, ErrFrameTooShort
    }
    h, err := ParseHeader(frame[:HeaderSize])
    if err != nil {
        return nil, err
    }
    if len(frame) != HeaderSize+crypto.NonceSize+int(h.Length) {
        return nil, ErrBadLength
    }
    nonce := frame[HeaderSize : HeaderSize+crypto.NonceSize]
    prefix, counter, err := crypto.ParseNonce(nonce)
    if err != nil {
        return nil, err
    }
    if counter != h.Seq {
        return nil, ErrSeqMismatch
    }
    aad := h.AAD()
    payload, err := r.aead.Open(nonce, frame[HeaderSize+crypto.NonceSize:], aad[:])
    if err != nil {
        return nil, err
    }
    if err := r.guard.Check(prefix, h.Seq, h.TimestampMs); err != nil {
        return nil, err
    }
    return &Message{Type: h.Type, Seq: h.Seq, TimestampMs: h.TimestampMs, Payload: payload}, nil
}

// Receive lit une trame sur le flux puis l'ouvre.
func (r *Receiver) Receive(rd io.Reader) (*Message, error) {
    frame, err := ReadFrame(rd)
    if err != nil {
        return nil, err
    }
    return r.Open(frame)
}