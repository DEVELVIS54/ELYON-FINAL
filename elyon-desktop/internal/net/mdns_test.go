package net

import (
	"bytes"
	"context"
	"encoding/binary"
	"math/rand/v2"
	"net"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"
)

func testResponder(t *testing.T, ips ...string) *Responder {
	t.Helper()
	r, err := NewResponder(ResponderConfig{
		DeviceUUID: pcUUID, Port: 41234,
		Addrs: func() []net.IP {
			var out []net.IP
			for _, s := range ips {
				out = append(out, net.ParseIP(s))
			}
			return out
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func query(t *testing.T, id uint16, qs ...dnsQuestion) []byte {
	t.Helper()
	b, err := (&dnsMsg{ID: id, Questions: qs}).pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMDNSID(t *testing.T) {
	a, err := MDNSID(pcUUID)
	if err != nil || len(a) != 16 {
		t.Fatal(err)
	}
	b, _ := MDNSID("123E4567-E89B-12D3-A456-426614174000")
	if a != b {
		t.Fatal("l'identifiant ne doit pas dependre de la casse")
	}
	if c, _ := MDNSID(phoneUUID); c == a {
		t.Fatal("deux UUID, un seul identifiant")
	}
	if bytes.Contains([]byte(a), []byte("123e4567")) {
		t.Fatal("l'UUID ne doit pas apparaitre en clair")
	}
}

func TestResponderAnswersPTRWithEverything(t *testing.T) {
	r := testResponder(t, "192.168.1.20", "10.0.0.5")
	resp, unicast := r.respond(query(t, 0, dnsQuestion{Name: "_ELYON._tcp.local.", Type: dnsTypePTR}), MDNSPort)
	if resp == nil || unicast {
		t.Fatal("reponse multicast attendue")
	}
	m, err := unpackDNS(resp)
	if err != nil || !m.isResponse() || m.ID != 0 || len(m.Questions) != 0 {
		t.Fatalf("reponse invalide: %v", err)
	}
	if len(m.Answers) != 1 || m.Answers[0].Type != dnsTypePTR || m.Answers[0].Target != r.Instance() || m.Answers[0].TTL != mdnsTTLSvc {
		t.Fatalf("PTR incorrect: %+v", m.Answers)
	}
	st := newLookupState()
	st.add(m)
	want, _ := MDNSID(pcUUID)
	got := st.addrs(want)
	slices.Sort(got)
	if !slices.Equal(got, []string{"10.0.0.5:41234", "192.168.1.20:41234"}) {
		t.Fatalf("adresses incorrectes: %v", got)
	}
	if len(st.addrs("0000000000000000")) != 0 {
		t.Fatal("un autre PC ne doit pas correspondre")
	}
	for _, rr := range m.Additional {
		if !rr.Flush {
			t.Fatal("SRV, TXT et A sont uniques : bit cache-flush attendu")
		}
	}
}

func TestResponderDirectQueries(t *testing.T) {
	r := testResponder(t, "192.168.1.20")
	host := "elyon-" + r.id[:8] + ".local."
	cases := []struct {
		q     dnsQuestion
		types []uint16
	}{
		{dnsQuestion{Name: r.Instance(), Type: dnsTypeSRV}, []uint16{dnsTypeSRV}},
		{dnsQuestion{Name: r.Instance(), Type: dnsTypeTXT}, []uint16{dnsTypeTXT}},
		{dnsQuestion{Name: r.Instance(), Type: dnsTypeANY}, []uint16{dnsTypeSRV, dnsTypeTXT}},
		{dnsQuestion{Name: host, Type: dnsTypeA}, []uint16{dnsTypeA}},
		{dnsQuestion{Name: mdnsServices, Type: dnsTypePTR}, []uint16{dnsTypePTR}},
	}
	for _, c := range cases {
		resp, _ := r.respond(query(t, 0, c.q), MDNSPort)
		m, err := unpackDNS(resp)
		if err != nil {
			t.Fatalf("%s/%d : %v", c.q.Name, c.q.Type, err)
		}
		var got []uint16
		for _, a := range m.Answers {
			got = append(got, a.Type)
		}
		if !slices.Equal(got, c.types) {
			t.Fatalf("%s/%d : types %v, attendu %v", c.q.Name, c.q.Type, got, c.types)
		}
	}
	for _, q := range []dnsQuestion{
		{Name: "_http._tcp.local.", Type: dnsTypePTR},
		{Name: r.Instance(), Type: dnsTypeA},
		{Name: "autre.local.", Type: dnsTypeA},
	} {
		if resp, _ := r.respond(query(t, 0, q), MDNSPort); resp != nil {
			t.Fatalf("%s/%d : aucune reponse attendue", q.Name, q.Type)
		}
	}
	// Une reponse recue ne doit jamais declencher de reponse.
	pkt := query(t, 0, dnsQuestion{Name: MDNSService, Type: dnsTypePTR})
	binary.BigEndian.PutUint16(pkt[2:], dnsFlagResponse)
	if resp, _ := r.respond(pkt, MDNSPort); resp != nil {
		t.Fatal("reponse a une reponse")
	}
}

func TestResponderLegacyAndQU(t *testing.T) {
	r := testResponder(t, "192.168.1.20")
	resp, unicast := r.respond(query(t, 0x1234, dnsQuestion{Name: MDNSService, Type: dnsTypePTR}), 50000)
	m, err := unpackDNS(resp)
	if err != nil || !unicast || m.ID != 0x1234 || len(m.Questions) != 1 {
		t.Fatal("requete legacy : reponse unicast avec le meme ID et la question")
	}
	for _, rr := range append(m.Answers, m.Additional...) {
		if rr.TTL > mdnsTTLLegacy || rr.Flush {
			t.Fatalf("legacy : TTL <= 10 s et sans cache-flush, obtenu %+v", rr)
		}
	}
	_, unicast = r.respond(query(t, 0, dnsQuestion{Name: MDNSService, Type: dnsTypePTR, Unicast: true}), MDNSPort)
	if !unicast {
		t.Fatal("bit QU : reponse unicast attendue")
	}
}

func TestGoodbyeHasZeroTTL(t *testing.T) {
	r := testResponder(t, "192.168.1.20")
	pkt, err := r.records(0, false)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := unpackDNS(pkt)
	if len(m.Answers) != 4 {
		t.Fatalf("PTR, SRV, TXT, A attendus, obtenu %d", len(m.Answers))
	}
	for _, rr := range m.Answers {
		if rr.TTL != 0 {
			t.Fatal("au revoir : TTL 0 attendu")
		}
	}
}

func TestDNSCompressionAndLimits(t *testing.T) {
	// Reponse compressee typique : le PTR pointe vers le nom de la question.
	b := []byte{0, 0, 0x84, 0, 0, 1, 0, 1, 0, 0, 0, 0}
	b, _ = appendName(b, MDNSService) // offset 12
	b = append(b, 0, 12, 0, 1)
	b = append(b, 0xc0, 12, 0, 12, 0, 1, 0, 0, 0, 10, 0, 6, 3, 'a', 'b', 'c', 0xc0, 12)
	m, err := unpackDNS(b)
	if err != nil {
		t.Fatal(err)
	}
	if m.Answers[0].Name != MDNSService || m.Answers[0].Target != "abc."+MDNSService {
		t.Fatalf("decompression incorrecte: %+v", m.Answers[0])
	}
	// Pointeur vers l'avant ou vers lui-meme : refuse.
	loop := []byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0xc0, 12, 0, 1, 0, 1}
	if _, err := unpackDNS(loop); err == nil {
		t.Fatal("boucle de compression acceptee")
	}
	fwd := []byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0xc0, 14, 0, 0, 1, 0, 1}
	if _, err := unpackDNS(fwd); err == nil {
		t.Fatal("pointeur vers l'avant accepte")
	}
	// Compteurs absurdes et label trop long.
	if _, err := unpackDNS([]byte{0, 0, 0, 0, 0xff, 0xff, 0, 0, 0, 0, 0, 0}); err == nil {
		t.Fatal("compteur absurde accepte")
	}
	if _, err := appendName(nil, string(bytes.Repeat([]byte{'a'}, 64))+".local."); err == nil {
		t.Fatal("label de 64 caracteres accepte")
	}
}

func TestDNSMutationsDoNotPanic(t *testing.T) {
	r := testResponder(t, "192.168.1.20")
	base, _ := r.records(1, false)
	q := query(t, 7, dnsQuestion{Name: MDNSService, Type: dnsTypePTR})
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 5000; i++ {
		src := base
		if i%2 == 1 {
			src = q
		}
		p := append([]byte(nil), src...)
		for j := 0; j < 1+rng.IntN(4); j++ {
			p[rng.IntN(len(p))] = byte(rng.Uint32())
		}
		if rng.IntN(4) == 0 {
			p = p[:rng.IntN(len(p))]
		}
		if m, err := unpackDNS(p); err == nil {
			newLookupState().add(m)
		}
		r.respond(p, MDNSPort)
	}
}

func FuzzUnpackDNS(f *testing.F) {
	r, _ := NewResponder(ResponderConfig{DeviceUUID: pcUUID, Port: 41234, Addrs: func() []net.IP { return []net.IP{net.IPv4(192, 168, 1, 2)} }})
	pkt, _ := r.records(1, false)
	f.Add(pkt)
	f.Fuzz(func(t *testing.T, b []byte) {
		if m, err := unpackDNS(b); err == nil {
			newLookupState().add(m)
		}
		r.respond(b, MDNSPort)
	})
}

// TestResponderAndLookupOverUDP fait dialoguer un vrai repondeur et Lookup sur
// la machine (requete unicast vers le port du repondeur, sans multicast).
//
// Sous Windows, ouvrir un port UDP declenche une alerte du pare-feu a chaque
// nouveau binaire de test : ce test n'y tourne qu'avec ELYON_TEST_MDNS=1.
func TestResponderAndLookupOverUDP(t *testing.T) {
	if runtime.GOOS == "windows" && os.Getenv("ELYON_TEST_MDNS") != "1" {
		t.Skip("definir ELYON_TEST_MDNS=1 pour lancer ce test sous Windows")
	}
	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip("UDP indisponible:", err)
	}
	port := probe.LocalAddr().(*net.UDPAddr).Port
	probe.Close()

	r, err := NewResponder(ResponderConfig{
		DeviceUUID: pcUUID, Port: 41234, MDNSPort: port,
		Addrs: func() []net.IP { return []net.IP{net.IPv4(192, 168, 1, 20)} },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(); err != nil {
		t.Skip("multicast indisponible sur cette machine:", err)
	}
	defer r.Close()

	ctx := context.Background()
	addrs, err := Lookup(ctx, LookupConfig{PCUUID: pcUUID, Target: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(addrs, []string{"192.168.1.20:41234"}) {
		t.Fatalf("adresses: %v", addrs)
	}
	start := time.Now()
	_, err = Lookup(ctx, LookupConfig{PCUUID: phoneUUID, Timeout: 200 * time.Millisecond, Target: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}})
	if err == nil || time.Since(start) > 2*time.Second {
		t.Fatal("un autre PC ne doit pas etre trouve, et l'attente doit etre bornee")
	}
}

func TestPreferIPv4(t *testing.T) {
	a, b, c := net.IPv4(192, 168, 56, 1), net.IPv4(192, 168, 1, 42), net.IPv4(10, 0, 0, 2)
	got := PreferIPv4([]net.IP{a, b, c}, net.IPv4(192, 168, 1, 42).To4())
	if !got[0].Equal(b) || !got[1].Equal(a) || !got[2].Equal(c) {
		t.Fatalf("ordre : %v", got)
	}
	got = PreferIPv4([]net.IP{a, b}, net.IPv4(8, 8, 8, 8))
	if !got[0].Equal(a) || len(got) != 2 {
		t.Fatalf("adresse preferee absente : ordre conserve attendu, %v", got)
	}
	if got := PreferIPv4([]net.IP{a}, nil); len(got) != 1 || !got[0].Equal(a) {
		t.Fatalf("sans preference : %v", got)
	}
}

func TestRouteIPv4(t *testing.T) {
	ip := RouteIPv4()
	if ip == nil {
		t.Skip("aucune route par defaut sur cette machine")
	}
	if ip.To4() == nil || ip.IsLoopback() {
		t.Fatalf("adresse inattendue : %v", ip)
	}
	t.Logf("route par defaut : %v ; ordre : %v", ip, LocalIPv4s())
}
