package net

import (
	"encoding/binary"
	"errors"
	"strings"
)

// Messages DNS minimaux pour mDNS (RFC 1035, RFC 6762) : questions et
// enregistrements PTR, SRV, TXT et A. Les noms sont ecrits sans compression et
// lus avec compression (pointeurs vers l'arriere uniquement, donc sans boucle).

const (
	dnsTypeA   uint16 = 1
	dnsTypePTR uint16 = 12
	dnsTypeTXT uint16 = 16
	dnsTypeSRV uint16 = 33
	dnsTypeANY uint16 = 255

	dnsClassIN    uint16 = 1
	dnsClassFlush uint16 = 0x8000 // bit cache-flush (reponse) ou QU (question)

	dnsFlagResponse uint16 = 0x8400 // QR=1, AA=1
	dnsMaxName             = 255
	dnsMaxPacket           = 9000
)

var errDNS = errors.New("net: message DNS invalide")

type dnsQuestion struct {
	Name    string // en minuscules, avec le point final
	Type    uint16
	Unicast bool // bit QU
}

type dnsRR struct {
	Name  string
	Type  uint16
	Flush bool
	TTL   uint32
	Data  []byte // RDATA brut (ecriture)
	// Champs decodes (lecture).
	Target string   // PTR, SRV
	Port   uint16   // SRV
	TXT    []string // TXT
	IPv4   [4]byte  // A
}

type dnsMsg struct {
	ID         uint16
	Flags      uint16
	Questions  []dnsQuestion
	Answers    []dnsRR
	Additional []dnsRR
}

func (m *dnsMsg) isResponse() bool { return m.Flags&0x8000 != 0 }

// --- ecriture ---

func appendName(b []byte, name string) ([]byte, error) {
	name = strings.TrimSuffix(name, ".")
	if len(name)+2 > dnsMaxName {
		return nil, errDNS
	}
	if name != "" {
		for _, l := range strings.Split(name, ".") {
			if len(l) == 0 || len(l) > 63 {
				return nil, errDNS
			}
			b = append(b, byte(len(l)))
			b = append(b, l...)
		}
	}
	return append(b, 0), nil
}

func (m *dnsMsg) pack() ([]byte, error) {
	b := make([]byte, 12, 512)
	binary.BigEndian.PutUint16(b[0:], m.ID)
	binary.BigEndian.PutUint16(b[2:], m.Flags)
	binary.BigEndian.PutUint16(b[4:], uint16(len(m.Questions)))
	binary.BigEndian.PutUint16(b[6:], uint16(len(m.Answers)))
	binary.BigEndian.PutUint16(b[10:], uint16(len(m.Additional)))
	var err error
	for _, q := range m.Questions {
		if b, err = appendName(b, q.Name); err != nil {
			return nil, err
		}
		class := dnsClassIN
		if q.Unicast {
			class |= dnsClassFlush
		}
		b = binary.BigEndian.AppendUint16(b, q.Type)
		b = binary.BigEndian.AppendUint16(b, class)
	}
	for _, rr := range append(append([]dnsRR{}, m.Answers...), m.Additional...) {
		if b, err = appendName(b, rr.Name); err != nil {
			return nil, err
		}
		class := dnsClassIN
		if rr.Flush {
			class |= dnsClassFlush
		}
		b = binary.BigEndian.AppendUint16(b, rr.Type)
		b = binary.BigEndian.AppendUint16(b, class)
		b = binary.BigEndian.AppendUint32(b, rr.TTL)
		if len(rr.Data) > 0xffff {
			return nil, errDNS
		}
		b = binary.BigEndian.AppendUint16(b, uint16(len(rr.Data)))
		b = append(b, rr.Data...)
	}
	if len(b) > dnsMaxPacket {
		return nil, errDNS
	}
	return b, nil
}

func rrPTR(name, target string, ttl uint32) (dnsRR, error) {
	d, err := appendName(nil, target)
	return dnsRR{Name: name, Type: dnsTypePTR, TTL: ttl, Data: d}, err
}

func rrSRV(name, target string, port uint16, ttl uint32) (dnsRR, error) {
	d := make([]byte, 6)
	binary.BigEndian.PutUint16(d[4:], port)
	d, err := appendName(d, target)
	return dnsRR{Name: name, Type: dnsTypeSRV, Flush: true, TTL: ttl, Data: d}, err
}

func rrTXT(name string, items []string, ttl uint32) (dnsRR, error) {
	var d []byte
	for _, it := range items {
		if len(it) > 255 {
			return dnsRR{}, errDNS
		}
		d = append(d, byte(len(it)))
		d = append(d, it...)
	}
	return dnsRR{Name: name, Type: dnsTypeTXT, Flush: true, TTL: ttl, Data: d}, nil
}

func rrA(name string, ip [4]byte, ttl uint32) dnsRR {
	return dnsRR{Name: name, Type: dnsTypeA, Flush: true, TTL: ttl, Data: ip[:]}
}

// --- lecture ---

// readName lit un nom (avec compression) et renvoie la position qui suit.
func readName(b []byte, off int) (string, int, error) {
	var sb strings.Builder
	end := -1
	for {
		if off >= len(b) {
			return "", 0, errDNS
		}
		l := int(b[off])
		switch {
		case l == 0:
			off++
			if end < 0 {
				end = off
			}
			name := strings.ToLower(sb.String())
			if len(name) > dnsMaxName {
				return "", 0, errDNS
			}
			if name == "" {
				name = "."
			}
			return name, end, nil
		case l&0xc0 == 0xc0:
			if off+1 >= len(b) {
				return "", 0, errDNS
			}
			ptr := int(binary.BigEndian.Uint16(b[off:]) & 0x3fff)
			if ptr >= off { // uniquement vers l'arriere : pas de boucle possible
				return "", 0, errDNS
			}
			if end < 0 {
				end = off + 2
			}
			off = ptr
		case l&0xc0 != 0:
			return "", 0, errDNS
		default:
			if off+1+l > len(b) {
				return "", 0, errDNS
			}
			sb.Write(b[off+1 : off+1+l])
			sb.WriteByte('.')
			if sb.Len() > dnsMaxName {
				return "", 0, errDNS
			}
			off += 1 + l
		}
	}
}

func unpackDNS(b []byte) (*dnsMsg, error) {
	if len(b) < 12 || len(b) > dnsMaxPacket {
		return nil, errDNS
	}
	m := &dnsMsg{ID: binary.BigEndian.Uint16(b[0:]), Flags: binary.BigEndian.Uint16(b[2:])}
	qd := int(binary.BigEndian.Uint16(b[4:]))
	an := int(binary.BigEndian.Uint16(b[6:]))
	ns := int(binary.BigEndian.Uint16(b[8:]))
	ar := int(binary.BigEndian.Uint16(b[10:]))
	// Chaque entree occupe au moins 5 octets : refuse les compteurs absurdes.
	if (qd+an+ns+ar)*5 > len(b) {
		return nil, errDNS
	}
	off := 12
	for i := 0; i < qd; i++ {
		name, n, err := readName(b, off)
		if err != nil || n+4 > len(b) {
			return nil, errDNS
		}
		class := binary.BigEndian.Uint16(b[n+2:])
		m.Questions = append(m.Questions, dnsQuestion{
			Name: name, Type: binary.BigEndian.Uint16(b[n:]), Unicast: class&dnsClassFlush != 0,
		})
		off = n + 4
	}
	for i := 0; i < an+ns+ar; i++ {
		rr, n, err := readRR(b, off)
		if err != nil {
			return nil, err
		}
		off = n
		switch {
		case i < an:
			m.Answers = append(m.Answers, rr)
		case i >= an+ns:
			m.Additional = append(m.Additional, rr)
		}
	}
	return m, nil
}

func readRR(b []byte, off int) (dnsRR, int, error) {
	var rr dnsRR
	name, n, err := readName(b, off)
	if err != nil || n+10 > len(b) {
		return rr, 0, errDNS
	}
	rr.Name = name
	rr.Type = binary.BigEndian.Uint16(b[n:])
	rr.Flush = binary.BigEndian.Uint16(b[n+2:])&dnsClassFlush != 0
	rr.TTL = binary.BigEndian.Uint32(b[n+4:])
	rdlen := int(binary.BigEndian.Uint16(b[n+8:]))
	start := n + 10
	if start+rdlen > len(b) {
		return rr, 0, errDNS
	}
	rd := b[start : start+rdlen]
	switch rr.Type {
	case dnsTypePTR:
		if rr.Target, _, err = readName(b, start); err != nil {
			return rr, 0, err
		}
	case dnsTypeSRV:
		if rdlen < 7 {
			return rr, 0, errDNS
		}
		rr.Port = binary.BigEndian.Uint16(rd[4:])
		if rr.Target, _, err = readName(b, start+6); err != nil {
			return rr, 0, err
		}
	case dnsTypeTXT:
		for i := 0; i < len(rd); {
			l := int(rd[i])
			if i+1+l > len(rd) {
				return rr, 0, errDNS
			}
			rr.TXT = append(rr.TXT, string(rd[i+1:i+1+l]))
			i += 1 + l
		}
	case dnsTypeA:
		if rdlen != 4 {
			return rr, 0, errDNS
		}
		copy(rr.IPv4[:], rd)
	}
	return rr, start + rdlen, nil
}
