// Spike Sprint 0 : banc de mesure cote PC pour l'application d'essai Android
// (spikes/clipboard-tile-android). Ce n'est PAS le protocole Elyon : trames
// en clair, sans chiffrement, uniquement pour mesurer et observer.
//
// Trame : type (1 octet) | longueur (4 octets, grand-boutiste) | donnees.
//
//	0x01 PING   telephone -> PC : donnees opaques, renvoyees telles quelles (PONG)
//	0x02 PONG   PC -> telephone
//	0x10 CLIP   dans les deux sens : texte UTF-8
//	0x20 REPORT telephone -> PC : resultat de mesure (texte), ecrit au journal
//	0x30 HELLO  telephone -> PC : description de l'appareil
//
// Commandes :
//
//	go run . serve [-addr :41235] [-push-every 0] [-log sprint0.log]
//	go run . push "texte"      (envoie un CLIP aux telephones connectes)
//
// La commande push passe par un port de controle local (127.0.0.1:41236).
package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	tPing   = 0x01
	tPong   = 0x02
	tClip   = 0x10
	tReport = 0x20
	tHello  = 0x30

	maxFrame    = 1 << 20
	controlAddr = "127.0.0.1:41236"
)

func writeFrame(w io.Writer, t byte, data []byte) error {
	buf := make([]byte, 5+len(data))
	buf[0] = t
	binary.BigEndian.PutUint32(buf[1:], uint32(len(data)))
	copy(buf[5:], data)
	_, err := w.Write(buf)
	return err
}

func readFrame(r io.Reader) (byte, []byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(hdr[1:])
	if n > maxFrame {
		return 0, nil, errors.New("trame trop grande")
	}
	data := make([]byte, n)
	_, err := io.ReadFull(r, data)
	return hdr[0], data, err
}

type peer struct {
	conn net.Conn
	mu   sync.Mutex
	name string
}

func (p *peer) send(t byte, data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return writeFrame(p.conn, t, data)
}

type server struct {
	mu    sync.Mutex
	peers map[*peer]bool
	log   *log.Logger
}

func (s *server) broadcast(text string) int {
	s.mu.Lock()
	ps := make([]*peer, 0, len(s.peers))
	for p := range s.peers {
		ps = append(ps, p)
	}
	s.mu.Unlock()
	n := 0
	for _, p := range ps {
		if err := p.send(tClip, []byte(text)); err == nil {
			n++
		}
	}
	return n
}

func (s *server) handle(c net.Conn) {
	p := &peer{conn: c, name: c.RemoteAddr().String()}
	s.mu.Lock()
	s.peers[p] = true
	s.mu.Unlock()
	s.log.Printf("CONNEXION %s", p.name)
	var lastSeen time.Time
	defer func() {
		s.mu.Lock()
		delete(s.peers, p)
		s.mu.Unlock()
		c.Close()
	}()
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
	}
	for {
		t, data, err := readFrame(c)
		if err != nil {
			s.log.Printf("DECONNEXION %s : %v", p.name, err)
			return
		}
		now := time.Now()
		gap := ""
		if !lastSeen.IsZero() {
			gap = fmt.Sprintf(" (silence de %.1f s)", now.Sub(lastSeen).Seconds())
		}
		lastSeen = now
		switch t {
		case tPing:
			if err := p.send(tPong, data); err != nil {
				return
			}
			if len(data) > 0 && data[0] == 'K' { // keepalive : journalise pour Doze
				s.log.Printf("KEEPALIVE %s%s", p.name, gap)
			}
		case tClip:
			s.log.Printf("CLIP recu de %s : %d octets : %q", p.name, len(data), clip(string(data)))
		case tReport:
			s.log.Printf("RAPPORT %s :\n%s", p.name, data)
		case tHello:
			p.name = fmt.Sprintf("%s [%s]", c.RemoteAddr(), data)
			s.log.Printf("HELLO %s", p.name)
		default:
			s.log.Printf("trame inconnue 0x%02x de %s", t, p.name)
		}
	}
}

func clip(s string) string {
	if len(s) > 80 {
		return s[:80] + "..."
	}
	return s
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":41235", "adresse d'ecoute")
	every := fs.Duration("push-every", 0, "envoie un CLIP horodate a intervalle regulier (0 = jamais)")
	logPath := fs.String("log", "", "fichier journal (en plus de la sortie standard)")
	fs.Parse(args)

	var out io.Writer = os.Stdout
	if *logPath != "" {
		f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()
		out = io.MultiWriter(os.Stdout, f)
	}
	s := &server{peers: map[*peer]bool{}, log: log.New(out, "", log.Ltime|log.Lmicroseconds)}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	ctl, err := net.Listen("tcp", controlAddr)
	if err != nil {
		return err
	}
	s.log.Printf("ecoute sur %s (controle %s)", ln.Addr(), controlAddr)

	go func() {
		for {
			c, err := ctl.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadString('\n')
			text := strings.TrimRight(line, "\r\n")
			n := s.broadcast(text)
			s.log.Printf("PUSH %q vers %d telephone(s)", clip(text), n)
			fmt.Fprintf(c, "%d\n", n)
			c.Close()
		}
	}()
	if *every > 0 {
		go func() {
			for i := 1; ; i++ {
				time.Sleep(*every)
				text := fmt.Sprintf("push-auto #%d envoye a %s", i, time.Now().Format("15:04:05.000"))
				n := s.broadcast(text)
				s.log.Printf("PUSH-AUTO #%d vers %d telephone(s)", i, n)
			}
		}()
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go s.handle(c)
	}
}

func push(args []string) error {
	if len(args) != 1 {
		return errors.New(`usage : push "texte"`)
	}
	c, err := net.DialTimeout("tcp", controlAddr, 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	fmt.Fprintln(c, args[0])
	reply, _ := bufio.NewReader(c).ReadString('\n')
	fmt.Printf("envoye a %s telephone(s)\n", strings.TrimSpace(reply))
	return nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, `usage : serve [options] | push "texte"`)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(os.Args[2:])
	case "push":
		err = push(os.Args[2:])
	default:
		err = fmt.Errorf("commande inconnue : %s", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
