package protocol

import "encoding/binary"

// AAD renvoie l'en-tete encode (24 octets). Il sert a la fois de debut de
// trame et de donnees additionnelles authentifiees par AES-GCM : toute
// modification du type, de seq, de l'horodatage ou de la longueur fait
// echouer l'authentification.
func (h Header) AAD() [HeaderSize]byte {
	var b [HeaderSize]byte
	b[0] = Magic0
	b[1] = Magic1
	b[2] = Version
	b[3] = byte(h.Type)
	binary.BigEndian.PutUint64(b[4:12], h.Seq)
	binary.BigEndian.PutUint64(b[12:20], uint64(h.TimestampMs))
	binary.BigEndian.PutUint32(b[20:24], h.Length)
	return b
}
