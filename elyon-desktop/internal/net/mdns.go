package net

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Annonce mDNS du PC (RFC 6762 et 6763) sous _elyon._tcp.local :
//
//	_elyon._tcp.local.              PTR  elyon-<id8>._elyon._tcp.local.
//	elyon-<id8>._elyon._tcp.local.  SRV  0 0 <port> elyon-<id8>.local.
//	elyon-<id8>._elyon._tcp.local.  TXT  "v=1" "id=<id>"
//	elyon-<id8>.local.              A    <chaque IPv4 privee du PC>
//
// <id> = 16 premiers caracteres hexadecimaux de SHA-256("elyon-mdns-v1:" + UUID
// du PC en minuscules) ; <id8> = ses 8 premiers. Le telephone, qui connait
// l'UUID du PC, retrouve ainsi son PC sans que l'UUID soit diffuse en clair.
const (
	MDNSService = "_elyon._tcp.local."
	MDNSPort    = 5353
	mdnsTTLHost = 120
	mdnsTTLSvc  = 4500
	// Une reponse en unicast ("legacy") a un TTL d'au plus 10 s (RFC 6762, 6.7).
	mdnsTTLLegacy = 10
	mdnsServices  = "_services._dns-sd._udp.local."
)

var mdnsGroup = net.IPv4(224, 0, 0, 251)

// MDNSID calcule l'identifiant publie dans le TXT a partir de l'UUID du PC.
func MDNSID(pcUUID string) (string, error) {
	id, err := NormalizeUUID(pcUUID)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte("elyon-mdns-v1:" + id))
	return hex.EncodeToString(sum[:8]), nil
}

// ResponderConfig decrit l'annonce du PC.
type ResponderConfig struct {
	DeviceUUID string
	Port       int // port TCP d'Elyon
	// Addrs renvoie les IPv4 a annoncer ; nil = IPv4 privees des interfaces actives.
	Addrs func() []net.IP
	// MDNSPort permet aux tests d'utiliser un autre port que 5353.
	MDNSPort int
	Logf     func(format string, args ...any)
}

// Responder repond aux requetes mDNS pour le service Elyon.
type Responder struct {
	cfg      ResponderConfig
	id       string
	instance string
	host     string

	mu      sync.Mutex
	conns   []*net.UDPConn
	closed  bool
	recent  map[string]time.Time // anti-doublon des reponses multicast (1 s)
	wg      sync.WaitGroup
	stopAnn chan struct{}
}

// NewResponder valide la configuration.
func NewResponder(cfg ResponderConfig) (*Responder, error) {
	id, err := MDNSID(cfg.DeviceUUID)
	if err != nil {
		return nil, err
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, fmt.Errorf("%w: port", ErrInvalidConfig)
	}
	if cfg.Addrs == nil {
		cfg.Addrs = PrivateIPv4s
	}
	if cfg.MDNSPort == 0 {
		cfg.MDNSPort = MDNSPort
	}
	return &Responder{
		cfg: cfg, id: id,
		instance: "elyon-" + id[:8] + "." + MDNSService,
		host:     "elyon-" + id[:8] + ".local.",
		recent:   map[string]time.Time{},
		stopAnn:  make(chan struct{}),
	}, nil
}

// Instance renvoie le nom d'instance annonce (en minuscules).
func (r *Responder) Instance() string { return r.instance }

// PrivateIPv4s renvoie les IPv4 privees des interfaces actives (hors boucle locale).
func PrivateIPv4s() []net.IP {
	var out []net.IP
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok {
				if ip4 := ipn.IP.To4(); ip4 != nil && ip4.IsPrivate() {
					out = append(out, ip4)
				}
			}
		}
	}
	return out
}

func multicastIfaces() []*net.Interface {
	var out []*net.Interface
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for i := range ifaces {
		f := ifaces[i].Flags
		if f&net.FlagUp != 0 && f&net.FlagMulticast != 0 && f&net.FlagLoopback == 0 {
			out = append(out, &ifaces[i])
		}
	}
	return out
}

// Start ouvre une socket par interface multicast, puis annonce le service
// deux fois (a 1 s d'intervalle, RFC 6762 8.3).
func (r *Responder) Start() error {
	group := &net.UDPAddr{IP: mdnsGroup, Port: r.cfg.MDNSPort}
	var conns []*net.UDPConn
	var firstErr error
	for _, ifc := range multicastIfaces() {
		c, err := net.ListenMulticastUDP("udp4", ifc, group)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		conns = append(conns, c)
	}
	if len(conns) == 0 {
		c, err := net.ListenMulticastUDP("udp4", nil, group)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return fmt.Errorf("net: mDNS indisponible: %w", firstErr)
		}
		conns = append(conns, c)
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
		return ErrServerClosed
	}
	r.conns = conns
	r.mu.Unlock()
	for _, c := range conns {
		r.wg.Add(1)
		go r.serve(c)
	}
	r.wg.Add(1)
	go r.announce()
	return nil
}

// Close envoie un "au revoir" (TTL 0) et ferme les sockets.
func (r *Responder) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	conns := r.conns
	r.mu.Unlock()
	close(r.stopAnn)
	if pkt, err := r.records(0, false); err == nil {
		r.multicast(conns, pkt)
	}
	for _, c := range conns {
		c.Close()
	}
	r.wg.Wait()
	return nil
}

func (r *Responder) announce() {
	defer r.wg.Done()
	for i := 0; i < 2; i++ {
		if i > 0 {
			select {
			case <-time.After(time.Second):
			case <-r.stopAnn:
				return
			}
		}
		r.mu.Lock()
		conns := r.conns
		r.mu.Unlock()
		if pkt, err := r.records(1, false); err == nil {
			r.multicast(conns, pkt)
		}
	}
}

func (r *Responder) multicast(conns []*net.UDPConn, pkt []byte) {
	dst := &net.UDPAddr{IP: mdnsGroup, Port: r.cfg.MDNSPort}
	for _, c := range conns {
		_, _ = c.WriteToUDP(pkt, dst)
	}
}

func (r *Responder) serve(c *net.UDPConn) {
	defer r.wg.Done()
	buf := make([]byte, dnsMaxPacket)
	for {
		n, src, err := c.ReadFromUDP(buf)
		if err != nil {
			r.mu.Lock()
			closed := r.closed
			r.mu.Unlock()
			if !closed && r.cfg.Logf != nil {
				r.cfg.Logf("net: mDNS arrete sur une interface : %v", err)
			}
			return
		}
		resp, unicast := r.respond(buf[:n], src.Port)
		if resp == nil {
			continue
		}
		if unicast {
			_, _ = c.WriteToUDP(resp, src)
			continue
		}
		if r.dedupe(resp) {
			r.multicast([]*net.UDPConn{c}, resp)
		}
	}
}

// dedupe evite d'envoyer deux fois la meme reponse multicast en moins d'une
// seconde (plusieurs sockets peuvent recevoir la meme requete).
func (r *Responder) dedupe(resp []byte) bool {
	key := string(resp)
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, t := range r.recent {
		if now.Sub(t) > time.Second {
			delete(r.recent, k)
		}
	}
	if t, ok := r.recent[key]; ok && now.Sub(t) <= time.Second {
		return false
	}
	r.recent[key] = now
	return true
}

// records construit une reponse complete (PTR, SRV, TXT, A). ttlScale vaut 1
// (annonce) ou 0 (au revoir).
func (r *Responder) records(ttlScale uint32, legacy bool) ([]byte, error) {
	m := &dnsMsg{Flags: dnsFlagResponse}
	ans, err := r.allRRs(ttlScale, legacy)
	if err != nil {
		return nil, err
	}
	m.Answers = ans
	return m.pack()
}

func (r *Responder) ttl(base uint32, scale uint32, legacy bool) uint32 {
	t := base * scale
	if legacy && t > mdnsTTLLegacy {
		t = mdnsTTLLegacy
	}
	return t
}

func (r *Responder) ptr(scale uint32, legacy bool) (dnsRR, error) {
	return rrPTR(MDNSService, r.instance, r.ttl(mdnsTTLSvc, scale, legacy))
}

func (r *Responder) srv(scale uint32, legacy bool) (dnsRR, error) {
	return rrSRV(r.instance, r.host, uint16(r.cfg.Port), r.ttl(mdnsTTLHost, scale, legacy))
}

func (r *Responder) txt(scale uint32, legacy bool) (dnsRR, error) {
	return rrTXT(r.instance, []string{"v=1", "id=" + r.id}, r.ttl(mdnsTTLSvc, scale, legacy))
}

func (r *Responder) aRecords(scale uint32, legacy bool) []dnsRR {
	var out []dnsRR
	for _, ip := range r.cfg.Addrs() {
		if ip4 := ip.To4(); ip4 != nil {
			out = append(out, rrA(r.host, [4]byte(ip4), r.ttl(mdnsTTLHost, scale, legacy)))
		}
	}
	return out
}

func (r *Responder) allRRs(scale uint32, legacy bool) ([]dnsRR, error) {
	p, err := r.ptr(scale, legacy)
	if err != nil {
		return nil, err
	}
	s, err := r.srv(scale, legacy)
	if err != nil {
		return nil, err
	}
	t, err := r.txt(scale, legacy)
	if err != nil {
		return nil, err
	}
	return append([]dnsRR{p, s, t}, r.aRecords(scale, legacy)...), nil
}

// respond calcule la reponse a une requete. srcPort different de 5353 signifie
// une requete "legacy" : reponse en unicast, avec le meme ID et les questions.
// unicast vaut aussi true si la requete demande une reponse unicast (bit QU).
func (r *Responder) respond(pkt []byte, srcPort int) (resp []byte, unicast bool) {
	q, err := unpackDNS(pkt)
	if err != nil || q.isResponse() || len(q.Questions) == 0 {
		return nil, false
	}
	legacy := srcPort != r.cfg.MDNSPort
	var ans, add []dnsRR
	seen := map[string]bool{}
	addRR := func(dst *[]dnsRR, rr dnsRR, err error) {
		if err != nil {
			return
		}
		k := rr.Name + "/" + strconv.Itoa(int(rr.Type)) + "/" + string(rr.Data)
		if !seen[k] {
			seen[k] = true
			*dst = append(*dst, rr)
		}
	}
	wantQU := true
	for _, qq := range q.Questions {
		if !qq.Unicast {
			wantQU = false
		}
		name := strings.ToLower(qq.Name)
		any := qq.Type == dnsTypeANY
		switch name {
		case mdnsServices:
			if qq.Type == dnsTypePTR || any {
				p, err := rrPTR(mdnsServices, MDNSService, r.ttl(mdnsTTLSvc, 1, legacy))
				addRR(&ans, p, err)
			}
		case MDNSService:
			if qq.Type == dnsTypePTR || any {
				p, err := r.ptr(1, legacy)
				addRR(&ans, p, err)
				s, err := r.srv(1, legacy)
				addRR(&add, s, err)
				t, err := r.txt(1, legacy)
				addRR(&add, t, err)
				for _, a := range r.aRecords(1, legacy) {
					addRR(&add, a, nil)
				}
			}
		case r.instance:
			if qq.Type == dnsTypeSRV || any {
				s, err := r.srv(1, legacy)
				addRR(&ans, s, err)
				for _, a := range r.aRecords(1, legacy) {
					addRR(&add, a, nil)
				}
			}
			if qq.Type == dnsTypeTXT || any {
				t, err := r.txt(1, legacy)
				addRR(&ans, t, err)
			}
		case r.host:
			if qq.Type == dnsTypeA || any {
				for _, a := range r.aRecords(1, legacy) {
					addRR(&ans, a, nil)
				}
			}
		}
	}
	if len(ans) == 0 {
		return nil, false
	}
	m := &dnsMsg{Flags: dnsFlagResponse, Answers: ans, Additional: add}
	if legacy {
		m.ID = q.ID
		m.Questions = q.Questions
		// Pas de bit cache-flush dans une reponse legacy (RFC 6762, 6.7).
		for _, l := range [][]dnsRR{m.Answers, m.Additional} {
			for i := range l {
				l[i].Flush = false
			}
		}
	}
	out, err := m.pack()
	if err != nil {
		return nil, false
	}
	return out, legacy || wantQU
}

// LookupConfig decrit une recherche mDNS (cote telephone ; reference et tests).
type LookupConfig struct {
	// PCUUID est l'UUID du PC recherche.
	PCUUID string
	// Target remplace le groupe multicast (tests) ; nil = 224.0.0.251:5353.
	Target *net.UDPAddr
	// Timeout borne l'attente des reponses (0 = 2 s).
	Timeout time.Duration
}

// Lookup envoie une requete PTR pour _elyon._tcp.local et renvoie les adresses
// "ip:port" du PC dont l'identifiant correspond. La requete est envoyee depuis
// un port ephemere : les repondeurs repondent en unicast.
func Lookup(ctx context.Context, cfg LookupConfig) ([]string, error) {
	want, err := MDNSID(cfg.PCUUID)
	if err != nil {
		return nil, err
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	target := cfg.Target
	if target == nil {
		target = &net.UDPAddr{IP: mdnsGroup, Port: MDNSPort}
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.SetReadDeadline(time.Unix(1, 0)) })
	defer stop()

	q := &dnsMsg{ID: 0x454c, Questions: []dnsQuestion{{Name: MDNSService, Type: dnsTypePTR}}}
	pkt, err := q.pack()
	if err != nil {
		return nil, err
	}
	if _, err := c.WriteToUDP(pkt, target); err != nil {
		return nil, err
	}
	res := newLookupState()
	buf := make([]byte, dnsMaxPacket)
	for {
		n, _, err := c.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("net: PC introuvable par mDNS: %w", ctx.Err())
			}
			return nil, err
		}
		m, err := unpackDNS(buf[:n])
		if err != nil || !m.isResponse() {
			continue
		}
		res.add(m)
		if addrs := res.addrs(want); len(addrs) > 0 {
			return addrs, nil
		}
	}
}

type lookupState struct {
	srv   map[string]dnsRR
	txtID map[string]string
	ips   map[string][]net.IP
}

func newLookupState() *lookupState {
	return &lookupState{srv: map[string]dnsRR{}, txtID: map[string]string{}, ips: map[string][]net.IP{}}
}

func (s *lookupState) add(m *dnsMsg) {
	for _, rr := range append(append([]dnsRR{}, m.Answers...), m.Additional...) {
		switch rr.Type {
		case dnsTypeSRV:
			s.srv[rr.Name] = rr
		case dnsTypeTXT:
			for _, t := range rr.TXT {
				if v, ok := strings.CutPrefix(t, "id="); ok {
					s.txtID[rr.Name] = strings.ToLower(v)
				}
			}
		case dnsTypeA:
			ip := net.IP(rr.IPv4[:])
			if !containsIP(s.ips[rr.Name], ip) {
				s.ips[rr.Name] = append(s.ips[rr.Name], net.IPv4(ip[0], ip[1], ip[2], ip[3]))
			}
		}
	}
}

func containsIP(l []net.IP, ip net.IP) bool {
	for _, x := range l {
		if x.Equal(ip) {
			return true
		}
	}
	return false
}

func (s *lookupState) addrs(wantID string) []string {
	var out []string
	for inst, id := range s.txtID {
		if id != wantID || !strings.HasSuffix(inst, "."+MDNSService) {
			continue
		}
		srv, ok := s.srv[inst]
		if !ok || srv.Port == 0 {
			continue
		}
		for _, ip := range s.ips[srv.Target] {
			out = append(out, net.JoinHostPort(ip.String(), strconv.Itoa(int(srv.Port))))
		}
	}
	return out
}

// routeProbe est une adresse de documentation (TEST-NET-1, RFC 5737). Une
// socket UDP « connectee » vers elle n'envoie aucun paquet : le systeme
// choisit seulement l'interface de la route par defaut.
const routeProbe = "192.0.2.1:9"

// RouteIPv4 renvoie l'adresse locale de l'interface de la route par defaut,
// ou nil s'il n'y en a pas (point d'acces sans route, par exemple).
func RouteIPv4() net.IP {
	c, err := net.Dial("udp4", routeProbe)
	if err != nil {
		return nil
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		if ip4 := a.IP.To4(); ip4 != nil {
			return ip4
		}
	}
	return nil
}

// PreferIPv4 place preferred en tete de ips s'il en fait partie ; l'ordre des
// autres adresses est conserve. Les cartes virtuelles (VirtualBox, Hyper-V)
// ont aussi des adresses privees : l'adresse de la route par defaut est
// celle que le telephone peut joindre.
func PreferIPv4(ips []net.IP, preferred net.IP) []net.IP {
	out := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		if preferred != nil && ip.Equal(preferred) {
			out = append([]net.IP{ip}, out...)
			continue
		}
		out = append(out, ip)
	}
	return out
}

// LocalIPv4s renvoie les IPv4 privees, celle de la route par defaut d'abord.
func LocalIPv4s() []net.IP { return PreferIPv4(PrivateIPv4s(), RouteIPv4()) }
