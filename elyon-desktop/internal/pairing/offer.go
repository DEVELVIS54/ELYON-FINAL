package pairing

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"elyon/internal/crypto"
)

const (
	minPort   = 1024
	maxPort   = 65535
	maxURILen = 512
)

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Offer est le contenu du QR code : ou se connecter et comment s'authentifier.
type Offer struct {
	IP         string // adresse du PC sur le reseau local
	Port       int    // port TCP d'Elyon sur le PC
	DeviceUUID string // identifiant du PC (sert a le retrouver par mDNS)
	Key        []byte // K_master, 32 octets
	Token      []byte // jeton a usage unique, 16 octets
}

// Validate verifie tous les champs.
func (o Offer) Validate() error {
	if net.ParseIP(o.IP) == nil {
		return fmt.Errorf("%w: adresse IP", ErrInvalidURI)
	}
	if o.Port < minPort || o.Port > maxPort {
		return fmt.Errorf("%w: port", ErrInvalidURI)
	}
	if !uuidRe.MatchString(o.DeviceUUID) {
		return fmt.Errorf("%w: uuid", ErrInvalidURI)
	}
	if len(o.Key) != crypto.KeySize {
		return fmt.Errorf("%w: cle", ErrInvalidURI)
	}
	if len(o.Token) != TokenSize {
		return fmt.Errorf("%w: jeton", ErrInvalidURI)
	}
	return nil
}

var b64 = base64.RawURLEncoding

// URI encode l'offre : elyon://pair?v=1&ip=...&port=...&uuid=...&key=...&token=...
// L'ordre des parametres est fixe (resultat deterministe).
func (o Offer) URI() (string, error) {
	if err := o.Validate(); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s://%s?v=%d&ip=%s&port=%d&uuid=%s&key=%s&token=%s",
		URIScheme, URIHost, URIVersion, url.QueryEscape(net.ParseIP(o.IP).String()), o.Port,
		strings.ToLower(o.DeviceUUID), b64.EncodeToString(o.Key), b64.EncodeToString(o.Token)), nil
}

// ParseURI decode et valide strictement une URI d'appairage : schema et hote
// exacts, tous les parametres presents une seule fois, aucun parametre inconnu,
// encodages canoniques.
func ParseURI(s string) (Offer, error) {
	bad := func(why string) (Offer, error) { return Offer{}, fmt.Errorf("%w: %s", ErrInvalidURI, why) }
	if len(s) == 0 || len(s) > maxURILen {
		return bad("longueur")
	}
	for _, r := range s {
		if r <= 0x20 || r == 0x7f || r > 0x7e {
			return bad("caractere interdit")
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return bad("syntaxe")
	}
	if u.Scheme != URIScheme || u.Host != URIHost || u.Path != "" || u.Opaque != "" || u.Fragment != "" || u.User != nil {
		return bad("schema ou hote")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return bad("parametres")
	}
	allowed := map[string]bool{"v": true, "ip": true, "port": true, "uuid": true, "key": true, "token": true}
	for k, vals := range q {
		if !allowed[k] {
			return bad("parametre inconnu")
		}
		if len(vals) != 1 {
			return bad("parametre duplique")
		}
	}
	for k := range allowed {
		if _, ok := q[k]; !ok {
			return bad("parametre manquant : " + k)
		}
	}
	if q.Get("v") != strconv.Itoa(URIVersion) {
		return bad("version")
	}

	var o Offer
	ip := net.ParseIP(q.Get("ip"))
	if ip == nil {
		return bad("adresse IP")
	}
	o.IP = ip.String()

	portStr := q.Get("port")
	for _, c := range portStr {
		if c < '0' || c > '9' {
			return bad("port")
		}
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < minPort || port > maxPort || strconv.Itoa(port) != portStr {
		return bad("port")
	}
	o.Port = port

	if !uuidRe.MatchString(q.Get("uuid")) {
		return bad("uuid")
	}
	o.DeviceUUID = strings.ToLower(q.Get("uuid"))

	key, err := b64.DecodeString(q.Get("key"))
	if err != nil || len(key) != crypto.KeySize || b64.EncodeToString(key) != q.Get("key") {
		return bad("cle")
	}
	token, err := b64.DecodeString(q.Get("token"))
	if err != nil || len(token) != TokenSize || b64.EncodeToString(token) != q.Get("token") {
		return bad("jeton")
	}
	o.Key, o.Token = key, token
	return o, nil
}
