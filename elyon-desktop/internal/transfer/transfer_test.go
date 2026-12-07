package transfer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"elyon/internal/protocol"
)

type frame struct {
	t protocol.FrameType
	p []byte
}

// recorder est un appareil qui garde les trames recues.
type recorder struct {
	uuid string
	mu   sync.Mutex
	got  []frame
	err  error
}

func (r *recorder) PeerUUID() string { return r.uuid }

func (r *recorder) Send(t protocol.FrameType, p []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	r.got = append(r.got, frame{t, append([]byte(nil), p...)})
	return nil
}

func (r *recorder) frames() []frame {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]frame(nil), r.got...)
}

func (r *recorder) waitFor(t *testing.T, ft protocol.FrameType) frame {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, f := range r.frames() {
			if f.t == ft {
				return f
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("trame 0x%02x jamais envoyee", byte(ft))
	return frame{}
}

// end est une extremite de liaison : ce qu'on y envoie arrive, dans l'ordre,
// au gestionnaire d'en face.
type end struct {
	uuid string
	q    chan frame
}

func (e *end) PeerUUID() string { return e.uuid }

func (e *end) Send(t protocol.FrameType, p []byte) error {
	e.q <- frame{t, append([]byte(nil), p...)}
	return nil
}

// link relie deux gestionnaires : a voit l'appareil "B", b voit "A".
func link(t *testing.T, a, b *Manager) (toB, toA *end) {
	toB = &end{uuid: "B", q: make(chan frame, 1024)}
	toA = &end{uuid: "A", q: make(chan frame, 1024)}
	done := make(chan struct{})
	pump := func(q chan frame, m *Manager, from Peer) {
		for {
			select {
			case f := <-q:
				m.Handle(from, f.t, f.p)
			case <-done:
				return
			}
		}
	}
	go pump(toB.q, b, toA)
	go pump(toA.q, a, toB)
	t.Cleanup(func() { close(done) })
	return toB, toA
}

type result struct {
	mu     sync.Mutex
	paths  []string
	failed []error
	recv   chan string
}

func newResult() *result { return &result{recv: make(chan string, 16)} }

func receiver(t *testing.T, dir string, auto int64, ask func(string, string, int64) bool, res *result) *Manager {
	m := New(Config{
		Dir:           func() (string, error) { return dir, nil },
		AutoAcceptMax: func() int64 { return auto },
		Ask:           ask,
		OnReceived: func(_ string, p string) {
			res.mu.Lock()
			res.paths = append(res.paths, p)
			res.mu.Unlock()
			res.recv <- p
		},
		OnFailed: func(_, _ string, err error) {
			res.mu.Lock()
			res.failed = append(res.failed, err)
			res.mu.Unlock()
		},
		StallTimeout: 200 * time.Millisecond,
	})
	t.Cleanup(m.Close)
	return m
}

func writeFile(t *testing.T, dir, name string, size int) (string, []byte) {
	t.Helper()
	data := make([]byte, size)
	rand.Read(data)
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p, data
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func waitPath(t *testing.T, res *result) string {
	t.Helper()
	select {
	case p := <-res.recv:
		return p
	case <-time.After(5 * time.Second):
		t.Fatal("fichier jamais recu")
	}
	return ""
}

func TestSendReceiveAutoAccept(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	res := newResult()
	sender := New(Config{})
	recv := receiver(t, dst, 10<<20, nil, res)
	toB, _ := link(t, sender, recv)
	path, data := writeFile(t, src, "photo vacances.jpg", 3*BlockSize+1234)
	if err := sender.SendFile(context.Background(), toB, path); err != nil {
		t.Fatal(err)
	}
	got := waitPath(t, res)
	if filepath.Base(got) != "photo vacances.jpg" || filepath.Dir(got) != dst {
		t.Fatalf("chemin %q", got)
	}
	b, _ := os.ReadFile(got)
	if !bytes.Equal(b, data) {
		t.Fatal("contenu different")
	}
	if l := listDir(t, dst); len(l) != 1 {
		t.Fatalf("fichiers restants : %v", l)
	}
}

func TestSameNameIsNeverOverwritten(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	res := newResult()
	sender := New(Config{})
	recv := receiver(t, dst, 1<<20, nil, res)
	toB, _ := link(t, sender, recv)
	path, _ := writeFile(t, src, "a.txt", 10)
	os.WriteFile(filepath.Join(dst, "a.txt"), []byte("ancien"), 0o600)
	for i := 0; i < 2; i++ {
		if err := sender.SendFile(context.Background(), toB, path); err != nil {
			t.Fatal(err)
		}
		waitPath(t, res)
	}
	want := []string{"a (1).txt", "a (2).txt", "a.txt"}
	if l := listDir(t, dst); len(l) != 3 || l[0] != want[0] || l[1] != want[1] || l[2] != want[2] {
		t.Fatalf("fichiers : %v", l)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "a.txt")); string(b) != "ancien" {
		t.Fatal("fichier existant ecrase")
	}
}

func TestEmptyFile(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	res := newResult()
	sender := New(Config{})
	recv := receiver(t, dst, 1, nil, res)
	toB, _ := link(t, sender, recv)
	path, _ := writeFile(t, src, "vide.txt", 0)
	if err := sender.SendFile(context.Background(), toB, path); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(waitPath(t, res)); err != nil || fi.Size() != 0 {
		t.Fatal("fichier vide mal recu", err)
	}
}

func TestAskAcceptAndRefuse(t *testing.T) {
	for _, accept := range []bool{true, false} {
		src, dst := t.TempDir(), t.TempDir()
		res := newResult()
		var asked string
		var askedSize int64
		sender := New(Config{})
		recv := receiver(t, dst, 0, func(peer, name string, size int64) bool {
			asked, askedSize = name, size
			return accept
		}, res)
		toB, _ := link(t, sender, recv)
		path, _ := writeFile(t, src, "doc.pdf", 5000)
		err := sender.SendFile(context.Background(), toB, path)
		if accept {
			if err != nil {
				t.Fatal(err)
			}
			waitPath(t, res)
		} else {
			var ce *CancelError
			if !errors.As(err, &ce) || ce.Reason != ReasonRefused || !ce.Remote {
				t.Fatalf("erreur %v", err)
			}
			if l := listDir(t, dst); len(l) != 0 {
				t.Fatalf("fichiers : %v", l)
			}
		}
		if asked != "doc.pdf" || askedSize != 5000 {
			t.Fatalf("question : %q %d", asked, askedSize)
		}
	}
}

func TestNoAskRefusesLargeFiles(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	sender := New(Config{})
	recv := receiver(t, dst, 100, nil, newResult())
	toB, _ := link(t, sender, recv)
	path, _ := writeFile(t, src, "gros.bin", 101)
	var ce *CancelError
	if err := sender.SendFile(context.Background(), toB, path); !errors.As(err, &ce) || ce.Reason != ReasonRefused {
		t.Fatalf("erreur %v", err)
	}
}

// offer envoie une proposition a la main et renvoie son identifiant.
func offer(t *testing.T, m *Manager, p Peer, size int64, name string) ID {
	t.Helper()
	var id ID
	rand.Read(id[:])
	b, err := EncodeOffer(Offer{ID: id, Size: size, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	m.Handle(p, protocol.TypeFileOffer, b)
	return id
}

func block(t *testing.T, m *Manager, p Peer, id ID, off int64, data []byte) {
	t.Helper()
	b, err := EncodeBlock(id, off, data)
	if err != nil {
		t.Fatal(err)
	}
	m.Handle(p, protocol.TypeFileBlock, b)
}

func cancelReason(t *testing.T, r *recorder) Reason {
	t.Helper()
	f := r.waitFor(t, protocol.TypeFileCancel)
	_, reason, err := ParseCancel(f.p)
	if err != nil {
		t.Fatal(err)
	}
	return reason
}

func TestCorruptTransfersAreDeleted(t *testing.T) {
	cases := map[string]func(m *Manager, p Peer, id ID){
		"bloc hors ordre": func(m *Manager, p Peer, id ID) { block(t, m, p, id, 5, []byte("x")) },
		"trop de donnees": func(m *Manager, p Peer, id ID) { block(t, m, p, id, 0, make([]byte, 11)) },
		"empreinte fausse": func(m *Manager, p Peer, id ID) {
			block(t, m, p, id, 0, make([]byte, 10))
			m.Handle(p, protocol.TypeFileEnd, EncodeEnd(id, [32]byte{1}))
		},
		"fin trop tot": func(m *Manager, p Peer, id ID) {
			block(t, m, p, id, 0, make([]byte, 4))
			m.Handle(p, protocol.TypeFileEnd, EncodeEnd(id, sha256.Sum256(make([]byte, 4))))
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			dst := t.TempDir()
			res := newResult()
			m := receiver(t, dst, 1<<20, nil, res)
			p := &recorder{uuid: "tel"}
			id := offer(t, m, p, 10, "x.bin")
			p.waitFor(t, protocol.TypeFileAccept)
			run(m, p, id)
			if r := cancelReason(t, p); r != ReasonCorrupt {
				t.Fatalf("raison %v", r)
			}
			if l := listDir(t, dst); len(l) != 0 {
				t.Fatalf("fichiers restants : %v", l)
			}
			if m.Incoming() != 0 || len(res.failed) != 1 {
				t.Fatal("transfert non abandonne")
			}
		})
	}
}

func TestStalledTransferIsCancelled(t *testing.T) {
	dst := t.TempDir()
	m := receiver(t, dst, 1<<20, nil, newResult())
	p := &recorder{uuid: "tel"}
	id := offer(t, m, p, 10, "x.bin")
	block(t, m, p, id, 0, []byte("abc"))
	if r := cancelReason(t, p); r != ReasonTimeout {
		t.Fatalf("raison %v", r)
	}
	if l := listDir(t, dst); len(l) != 0 || m.Incoming() != 0 {
		t.Fatalf("fichiers restants : %v", l)
	}
}

func TestRemoteCancelDeletesPartialFile(t *testing.T) {
	dst := t.TempDir()
	res := newResult()
	m := receiver(t, dst, 1<<20, nil, res)
	p := &recorder{uuid: "tel"}
	id := offer(t, m, p, 10, "x.bin")
	block(t, m, p, id, 0, []byte("abc"))
	if l := listDir(t, dst); len(l) != 1 {
		t.Fatalf("fichier temporaire absent : %v", l)
	}
	m.Handle(p, protocol.TypeFileCancel, EncodeCancel(id, ReasonCancelled))
	if l := listDir(t, dst); len(l) != 0 || m.Incoming() != 0 {
		t.Fatalf("fichiers restants : %v", l)
	}
	var ce *CancelError
	if len(res.failed) != 1 || !errors.As(res.failed[0], &ce) || !ce.Remote {
		t.Fatalf("echec : %v", res.failed)
	}
	for _, f := range p.frames() {
		if f.t == protocol.TypeFileCancel {
			t.Fatal("annulation renvoyee a l'envoyeur")
		}
	}
}

func TestBusy(t *testing.T) {
	release := make(chan struct{})
	m := New(Config{
		Dir:         func() (string, error) { return t.TempDir(), nil },
		Ask:         func(string, string, int64) bool { <-release; return false },
		MaxIncoming: 1,
	})
	defer m.Close()
	defer close(release)
	p := &recorder{uuid: "tel"}
	offer(t, m, p, 10, "a")
	offer(t, m, p, 10, "b")
	if r := cancelReason(t, p); r != ReasonBusy {
		t.Fatalf("raison %v", r)
	}
}

func TestSenderTimeoutAndContext(t *testing.T) {
	src := t.TempDir()
	path, _ := writeFile(t, src, "a.txt", 10)
	m := New(Config{AnswerTimeout: 50 * time.Millisecond})
	p := &recorder{uuid: "tel"}
	var ce *CancelError
	if err := m.SendFile(context.Background(), p, path); !errors.As(err, &ce) || ce.Reason != ReasonTimeout {
		t.Fatalf("erreur %v", err)
	}
	if r := cancelReason(t, p); r != ReasonTimeout {
		t.Fatalf("raison %v", r)
	}

	ctx, cancel := context.WithCancel(context.Background())
	p2 := &recorder{uuid: "tel2"}
	go func() {
		p2.waitFor(t, protocol.TypeFileOffer)
		cancel()
	}()
	if err := New(Config{}).SendFile(ctx, p2, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("erreur %v", err)
	}
	if r := cancelReason(t, p2); r != ReasonCancelled {
		t.Fatalf("raison %v", r)
	}
}

func TestPeerGoneAndClose(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	path, _ := writeFile(t, src, "a.txt", 10)
	m := receiver(t, dst, 1<<20, nil, newResult())
	p := &recorder{uuid: "tel"}
	id := offer(t, m, p, 10, "x.bin")
	block(t, m, p, id, 0, []byte("abc"))
	errc := make(chan error, 1)
	go func() { errc <- m.SendFile(context.Background(), p, path) }()
	p.waitFor(t, protocol.TypeFileOffer)
	m.PeerGone("tel")
	if err := <-errc; !errors.Is(err, ErrPeerGone) {
		t.Fatalf("erreur %v", err)
	}
	if l := listDir(t, dst); len(l) != 0 || m.Incoming() != 0 {
		t.Fatalf("fichiers restants : %v", l)
	}
	m.Close()
	if err := m.SendFile(context.Background(), p, path); !errors.Is(err, ErrClosed) {
		t.Fatalf("erreur %v", err)
	}
	offer(t, m, p, 1, "y")
	if m.Incoming() != 0 {
		t.Fatal("proposition acceptee apres Close")
	}
}

func TestSendFileRejectsDirectories(t *testing.T) {
	if err := New(Config{}).SendFile(context.Background(), &recorder{}, t.TempDir()); !errors.Is(err, ErrNotFile) {
		t.Fatalf("erreur %v", err)
	}
}

func TestUnknownFramesAreIgnored(t *testing.T) {
	m := New(Config{})
	p := &recorder{uuid: "tel"}
	if m.Handle(p, protocol.TypeClipText, []byte("x")) {
		t.Fatal("trame presse-papiers prise pour une trame de fichier")
	}
	var id ID
	for _, f := range []frame{
		{protocol.TypeFileOffer, []byte{1, 2}},
		{protocol.TypeFileBlock, append(id[:], 0, 0, 0, 0, 0, 0, 0, 0, 'x')},
		{protocol.TypeFileEnd, make([]byte, 48)},
		{protocol.TypeFileAccept, make([]byte, 3)},
		{protocol.TypeFileCancel, make([]byte, 17)},
	} {
		if !m.Handle(p, f.t, f.p) {
			t.Fatal("trame de fichier non reconnue")
		}
	}
	if len(p.frames()) != 0 {
		t.Fatalf("reponses inattendues : %v", p.frames())
	}
}

func TestFormatSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 octets", 1023: "1023 octets", 1536: "1.5 Ko", 3 << 20: "3.0 Mo", 5 << 30: "5.0 Go"} {
		if got := FormatSize(n); got != want {
			t.Errorf("%d : %q", n, got)
		}
	}
}
