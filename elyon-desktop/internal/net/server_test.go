package net

import (
	"bytes"
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"elyon/internal/crypto"
	"elyon/internal/pairing"
	"elyon/internal/protocol"
)

func TestPairingThenMessagesBothWays(t *testing.T) {
	ts := startServer(t, nil)
	sess, offer := newPairingSession(t)
	ts.setPairing(sess)

	got := make(chan *protocol.Message, 4)
	cfg := dialCfg(offer.Key, offer.Token)
	cfg.OnMessage = func(c *Conn, m *protocol.Message) { got <- m }
	c, err := dial(t, ts.addr, cfg)
	if err != nil {
		t.Fatal(err)
	}
	sc := waitConn(t, ts.ev.connect)
	if !<-ts.ev.paired || sc.PeerUUID() != phoneUUID || c.PeerUUID() != pcUUID {
		t.Fatal("appairage mal signale")
	}
	if !bytes.Equal(ts.ks.get(phoneUUID), offer.Key) {
		t.Fatal("K_master du QR code non enregistree sous l'UUID du telephone")
	}
	if sess.State() != pairing.StateUsed {
		t.Fatal("la session d'appairage doit etre consommee")
	}
	if err := c.Send(protocol.TypeClipText, []byte("du telephone")); err != nil {
		t.Fatal(err)
	}
	if m := waitMsg(t, ts.ev.msgs); m.Type != protocol.TypeClipText || string(m.Payload) != "du telephone" {
		t.Fatal("message du telephone incorrect")
	}
	if n := ts.Broadcast(protocol.TypeClipRichText, []byte("<b>du PC</b>")); n != 1 {
		t.Fatalf("Broadcast : 1 envoi attendu, %d", n)
	}
	if m := waitMsg(t, got); m.Type != protocol.TypeClipRichText || string(m.Payload) != "<b>du PC</b>" {
		t.Fatal("message du PC incorrect")
	}

	// Reconnexion avec la cle enregistree (mode RESUME).
	c.Close()
	if err := waitErr(t, ts.ev.disconnect, 3*time.Second); !errors.Is(err, ErrClosedByPeer) {
		t.Fatalf("CLOSE attendu, obtenu %v", err)
	}
	c2, err := dial(t, ts.addr, dialCfg(offer.Key, nil))
	if err != nil {
		t.Fatal(err)
	}
	waitConn(t, ts.ev.connect)
	if <-ts.ev.paired {
		t.Fatal("une reconnexion n'est pas un appairage")
	}
	if err := c2.Send(protocol.TypeClipText, []byte("encore")); err != nil {
		t.Fatal(err)
	}
	if m := waitMsg(t, ts.ev.msgs); string(m.Payload) != "encore" {
		t.Fatal("message apres reconnexion incorrect")
	}
}

func TestPairingBadTokenThenRetry(t *testing.T) {
	ts := startServer(t, nil)
	sess, offer := newPairingSession(t)
	ts.setPairing(sess)

	bad := bytes.Repeat([]byte{0xee}, 16)
	if _, err := dial(t, ts.addr, dialCfg(offer.Key, bad)); !errors.Is(err, ErrBadToken) {
		t.Fatalf("ErrBadToken attendu, obtenu %v", err)
	}
	if ts.ks.get(phoneUUID) != nil || sess.State() != pairing.StatePending {
		t.Fatal("un mauvais jeton ne doit rien enregistrer ni fermer la session")
	}
	if _, err := dial(t, ts.addr, dialCfg(offer.Key, offer.Token)); err != nil {
		t.Fatal("le bon jeton doit encore fonctionner:", err)
	}
}

func TestPairingLockAfterThreeBadTokens(t *testing.T) {
	ts := startServer(t, nil)
	sess, offer := newPairingSession(t)
	ts.setPairing(sess)
	bad := bytes.Repeat([]byte{0xee}, 16)
	for i := 0; i < 2; i++ {
		if _, err := dial(t, ts.addr, dialCfg(offer.Key, bad)); !errors.Is(err, ErrBadToken) {
			t.Fatalf("essai %d : ErrBadToken attendu, obtenu %v", i+1, err)
		}
	}
	if _, err := dial(t, ts.addr, dialCfg(offer.Key, bad)); !errors.Is(err, ErrPairingRefused) {
		t.Fatalf("3e essai : ErrPairingRefused attendu, obtenu %v", err)
	}
	if _, err := dial(t, ts.addr, dialCfg(offer.Key, offer.Token)); !errors.Is(err, ErrPairingClosed) {
		t.Fatalf("session verrouillee : ErrPairingClosed attendu, obtenu %v", err)
	}
}

func TestPairingWithoutSession(t *testing.T) {
	ts := startServer(t, nil)
	key, _ := crypto.GenerateKey()
	if _, err := dial(t, ts.addr, dialCfg(key, bytes.Repeat([]byte{1}, 16))); !errors.Is(err, ErrPairingClosed) {
		t.Fatalf("ErrPairingClosed attendu, obtenu %v", err)
	}
	// Session expiree ou annulee : meme reponse.
	sess, offer := newPairingSession(t)
	sess.Cancel()
	ts.setPairing(sess)
	if _, err := dial(t, ts.addr, dialCfg(offer.Key, offer.Token)); !errors.Is(err, ErrPairingClosed) {
		t.Fatalf("session annulee : ErrPairingClosed attendu, obtenu %v", err)
	}
}

func TestPairingWrongKeyStoresNothing(t *testing.T) {
	ts := startServer(t, nil)
	sess, offer := newPairingSession(t)
	ts.setPairing(sess)
	wrong, _ := crypto.GenerateKey()
	if _, err := dial(t, ts.addr, dialCfg(wrong, offer.Token)); err == nil {
		t.Fatal("un telephone sans la bonne K_master ne doit pas s'appairer")
	}
	if ts.ks.get(phoneUUID) != nil || sess.State() != pairing.StatePending {
		t.Fatal("rien ne doit etre enregistre et le jeton doit rester valide")
	}
}

func TestResumeUnknownPeerAndWrongKey(t *testing.T) {
	ts := startServer(t, nil)
	key, _ := crypto.GenerateKey()
	if _, err := dial(t, ts.addr, dialCfg(key, nil)); !errors.Is(err, ErrUnknownPeer) || !IsPermanent(err) {
		t.Fatalf("ErrUnknownPeer attendu, obtenu %v", err)
	}
	ts.ks.PutKey(phoneUUID, key)
	wrong, _ := crypto.GenerateKey()
	if _, err := dial(t, ts.addr, dialCfg(wrong, nil)); err == nil {
		t.Fatal("mauvaise K_master acceptee")
	}
	select {
	case <-ts.ev.connect:
		t.Fatal("aucune connexion ne devait etre etablie")
	default:
	}
}

func TestPeerMismatch(t *testing.T) {
	ts, key := pairedServer(t, nil)
	cfg := dialCfg(key, nil)
	cfg.PeerUUID = "00000000-0000-4000-8000-000000000000"
	if _, err := dial(t, ts.addr, cfg); !errors.Is(err, ErrPeerMismatch) || IsPermanent(err) {
		t.Fatalf("ErrPeerMismatch (non permanente) attendue, obtenu %v", err)
	}
}

func TestKeepaliveKeepsIdleConnectionOpen(t *testing.T) {
	ts, key := pairedServer(t, nil)
	c, err := dial(t, ts.addr, dialCfg(key, nil))
	if err != nil {
		t.Fatal(err)
	}
	waitConn(t, ts.ev.connect)
	// Trois fois le delai d'inactivite sans message applicatif : les PING
	// automatiques doivent garder la connexion ouverte des deux cotes.
	select {
	case err := <-ts.ev.disconnect:
		t.Fatalf("connexion coupee malgre les PING : %v", err)
	case <-c.Done():
		t.Fatalf("connexion coupee cote telephone : %v", c.Err())
	case <-time.After(3 * fastTimeouts.Idle):
	}
}

func TestSilentPeerIsDisconnected(t *testing.T) {
	ts, key := pairedServer(t, nil)
	raw, err := net.Dial("tcp", ts.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	// Poignee de main sans demarrer la connexion : aucun PING ne part ensuite.
	if _, err := clientHandshake(raw, phoneUUID, pcUUID, dialCfg(key, nil), fastTimeouts); err != nil {
		t.Fatal(err)
	}
	waitConn(t, ts.ev.connect)
	start := time.Now()
	var ne net.Error
	if err := waitErr(t, ts.ev.disconnect, 3*time.Second); !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("depassement du delai d'inactivite attendu, obtenu %v", err)
	}
	if d := time.Since(start); d < fastTimeouts.Idle/2 {
		t.Fatalf("coupure trop rapide : %v", d)
	}
}

func TestHandshakeTimeoutAndGarbage(t *testing.T) {
	ts := startServer(t, nil)
	silent, err := net.Dial("tcp", ts.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	expectClosed(t, silent)

	for _, junk := range [][]byte{
		bytes.Repeat([]byte{0}, HelloSize),
		append([]byte{0x45, 0x48, 1, 0x07}, make([]byte, 32)...), // mode inconnu
		[]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n12345678"),
	} {
		c, err := net.Dial("tcp", ts.addr)
		if err != nil {
			t.Fatal(err)
		}
		c.Write(junk)
		expectClosed(t, c)
		c.Close()
	}
	select {
	case <-ts.ev.connect:
		t.Fatal("aucune connexion ne devait etre etablie")
	default:
	}
}

func TestTamperedFrameClosesConnection(t *testing.T) {
	ts, key := pairedServer(t, nil)
	c, err := dial(t, ts.addr, dialCfg(key, nil))
	if err != nil {
		t.Fatal(err)
	}
	waitConn(t, ts.ev.connect)
	frame, _ := c.sender.Seal(protocol.TypeClipText, []byte("secret"))
	frame[len(frame)-1] ^= 1
	c.raw.Write(frame)
	if err := waitErr(t, ts.ev.disconnect, 3*time.Second); !errors.Is(err, crypto.ErrAuth) {
		t.Fatalf("ErrAuth attendu, obtenu %v", err)
	}
	select {
	case <-c.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("le telephone doit voir la coupure")
	}
	if len(ts.Conns()) != 0 {
		t.Fatal("la connexion doit etre retiree du serveur")
	}
}

func TestNewConnectionReplacesOld(t *testing.T) {
	ts, key := pairedServer(t, nil)
	c1, err := dial(t, ts.addr, dialCfg(key, nil))
	if err != nil {
		t.Fatal(err)
	}
	s1 := waitConn(t, ts.ev.connect)
	c2, err := dial(t, ts.addr, dialCfg(key, nil))
	if err != nil {
		t.Fatal(err)
	}
	s2 := waitConn(t, ts.ev.connect)
	if err := waitErr(t, ts.ev.disconnect, 3*time.Second); !errors.Is(err, ErrReplaced) {
		t.Fatalf("ErrReplaced attendu, obtenu %v", err)
	}
	if !errors.Is(s1.Err(), ErrReplaced) || ts.Conn(phoneUUID) != s2 {
		t.Fatal("la nouvelle connexion doit remplacer l'ancienne")
	}
	select {
	case <-c1.Done():
		if !errors.Is(c1.Err(), ErrClosedByPeer) {
			t.Fatalf("l'ancienne connexion doit recevoir CLOSE, obtenu %v", c1.Err())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("l'ancienne connexion du telephone doit etre fermee")
	}
	if err := c2.Send(protocol.TypeClipText, []byte("ok")); err != nil {
		t.Fatal(err)
	}
	waitMsg(t, ts.ev.msgs)
}

func TestMaxHandshakesRefusesWithBusy(t *testing.T) {
	ts := startServer(t, func(c *ServerConfig) { c.MaxHandshakes = 1 })
	hold, err := net.Dial("tcp", ts.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	time.Sleep(100 * time.Millisecond) // le serveur occupe sa seule place
	c, err := net.Dial("tcp", ts.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	h, err := readHello(c)
	if err != nil || Status(h.Code) != StatusBusy || h.UUID != pcUUID {
		t.Fatalf("HELLO occupe attendu, obtenu %+v %v", h, err)
	}
}

func TestReservedTypesAndClosedConn(t *testing.T) {
	ts, key := pairedServer(t, nil)
	c, err := dial(t, ts.addr, dialCfg(key, nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, ty := range []protocol.FrameType{protocol.TypePairAck, protocol.TypePing, protocol.TypeClose} {
		if err := c.Send(ty, nil); !errors.Is(err, ErrUnexpectedFrame) {
			t.Fatalf("type %#x reserve accepte", ty)
		}
	}
	c.Close()
	if err := c.Send(protocol.TypeClipText, []byte("x")); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("ErrConnClosed attendu, obtenu %v", err)
	}
}

func TestConcurrentSendsArriveInOrder(t *testing.T) {
	ts, key := pairedServer(t, nil)
	c, err := dial(t, ts.addr, dialCfg(key, nil))
	if err != nil {
		t.Fatal(err)
	}
	const n = 300
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.Send(protocol.TypeClipText, []byte("x")); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var last uint64
	for i := 0; i < n; i++ {
		m := waitMsg(t, ts.ev.msgs)
		if m.Seq <= last {
			t.Fatal("seq non croissant")
		}
		last = m.Seq
	}
}

func TestLargeMessage(t *testing.T) {
	ts, key := pairedServer(t, nil)
	c, err := dial(t, ts.addr, dialCfg(key, nil))
	if err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte{0x5a}, protocol.MaxPayload)
	if err := c.Send(protocol.TypeFileBlock, big); err != nil {
		t.Fatal(err)
	}
	if m := waitMsg(t, ts.ev.msgs); !bytes.Equal(m.Payload, big) {
		t.Fatal("bloc de 2 Mio altere")
	}
}

func TestServerCloseClosesEverything(t *testing.T) {
	ts, key := pairedServer(t, nil)
	c, err := dial(t, ts.addr, dialCfg(key, nil))
	if err != nil {
		t.Fatal(err)
	}
	waitConn(t, ts.ev.connect)
	pending, err := net.Dial("tcp", ts.addr) // poignee de main en cours
	if err != nil {
		t.Fatal(err)
	}
	defer pending.Close()
	time.Sleep(50 * time.Millisecond)
	ts.Close()
	select {
	case <-c.Done():
		if !errors.Is(c.Err(), ErrClosedByPeer) {
			t.Fatalf("CLOSE attendu, obtenu %v", c.Err())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("le telephone doit etre deconnecte")
	}
	expectClosed(t, pending)
	if _, err := net.DialTimeout("tcp", ts.addr, time.Second); err == nil {
		t.Fatal("le serveur ne doit plus ecouter")
	}
}

func TestDialCancelledContext(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0") // accepte mais ne repond jamais
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	key, _ := crypto.GenerateKey()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := Dial(ctx, ln.Addr().String(), dialCfg(key, nil)); err == nil {
		t.Fatal("la poignee de main devait echouer")
	}
	if time.Since(start) > time.Second {
		t.Fatal("l'annulation du contexte doit interrompre la poignee de main")
	}
}

func TestConfigValidation(t *testing.T) {
	ks := newMemKS()
	if _, err := NewServer(ServerConfig{DeviceUUID: "x", Keys: ks}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("UUID invalide accepte")
	}
	if _, err := NewServer(ServerConfig{DeviceUUID: pcUUID}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("coffre absent accepte")
	}
	bad := Timeouts{Ping: time.Second, Idle: time.Second}
	if _, err := NewServer(ServerConfig{DeviceUUID: pcUUID, Keys: ks, Timeouts: bad}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("inactivite <= PING acceptee")
	}
	if _, err := Dial(context.Background(), "127.0.0.1:1", dialCfg(make([]byte, 16), nil)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("cle de 16 octets acceptee")
	}
	s, err := NewServer(ServerConfig{DeviceUUID: "123E4567-E89B-12D3-A456-426614174000", Keys: ks})
	if err != nil || s.cfg.DeviceUUID != pcUUID {
		t.Fatal("l'UUID du PC doit etre normalise en minuscules")
	}
	if s.Addr() != nil || s.Port() != 0 {
		t.Fatal("pas d'adresse avant Serve")
	}
}
