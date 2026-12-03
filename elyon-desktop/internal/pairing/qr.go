package pairing

import "errors"

// Encodeur de QR code (modele 2), mode octets, correction d'erreur M, versions
// 1 a 10. Il suffit pour l'URI d'appairage (environ 170 octets) et evite toute
// dependance externe.

// MaxQRBytes est la taille maximale des donnees encodables (version 10, niveau M).
const MaxQRBytes = 213

// ErrQRTooLong est renvoyee quand les donnees depassent MaxQRBytes.
var ErrQRTooLong = errors.New("pairing: donnees trop longues pour le QR code")

// Tables du niveau M, versions 1 a 10.
var (
	qrRawCodewords = [...]int{26, 44, 70, 100, 134, 172, 196, 242, 292, 346}
	qrBlocks       = [...]int{1, 1, 1, 2, 2, 4, 4, 4, 5, 5}
	qrEccPerBlock  = [...]int{10, 16, 26, 18, 24, 16, 18, 22, 22, 26}
	qrAlignment    = [...][]int{nil, {6, 18}, {6, 22}, {6, 26}, {6, 30}, {6, 34}, {6, 22, 38}, {6, 24, 42}, {6, 26, 46}, {6, 28, 50}}
)

// QR est un QR code encode (modules noirs et blancs).
type QR struct {
	Version int
	Size    int
	mods    [][]bool
}

// Black indique si le module (x, y) est noir ; hors limites, il est blanc.
func (q *QR) Black(x, y int) bool {
	return x >= 0 && y >= 0 && x < q.Size && y < q.Size && q.mods[y][x]
}

func qrVersionFor(n int) (int, error) {
	for v := 1; v <= 10; v++ {
		if n <= qrByteCapacity(v) {
			return v, nil
		}
	}
	return 0, ErrQRTooLong
}

func qrDataCodewords(v int) int {
	return qrRawCodewords[v-1] - qrBlocks[v-1]*qrEccPerBlock[v-1]
}

func qrCountBits(v int) int {
	if v >= 10 {
		return 16
	}
	return 8
}

func qrByteCapacity(v int) int {
	return (qrDataCodewords(v)*8 - 4 - qrCountBits(v)) / 8
}

// EncodeQR encode des octets en QR code (niveau M, plus petite version possible).
func EncodeQR(data []byte) (*QR, error) {
	v, err := qrVersionFor(len(data))
	if err != nil {
		return nil, err
	}
	codewords := qrInterleave(qrDataBits(data, v), v)

	b := newQRBuilder(v)
	b.drawFunctionPatterns()
	b.drawCodewords(codewords)

	best, bestScore := 0, -1
	for mask := 0; mask < 8; mask++ {
		b.applyMask(mask)
		b.drawFormatBits(mask)
		if score := b.penalty(); bestScore < 0 || score < bestScore {
			best, bestScore = mask, score
		}
		b.applyMask(mask) // annule le masque (il est involutif)
	}
	b.applyMask(best)
	b.drawFormatBits(best)
	return &QR{Version: v, Size: b.size, mods: b.mods}, nil
}

// qrDataBits construit les mots de code de donnees : en-tete, octets, terminateur, remplissage.
func qrDataBits(data []byte, v int) []byte {
	var bits []bool
	put := func(val, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, (val>>uint(i))&1 == 1)
		}
	}
	put(0x4, 4)
	put(len(data), qrCountBits(v))
	for _, c := range data {
		put(int(c), 8)
	}
	capBits := qrDataCodewords(v) * 8
	for i := 0; i < 4 && len(bits) < capBits; i++ {
		bits = append(bits, false)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	out := make([]byte, 0, qrDataCodewords(v))
	for i := 0; i < len(bits); i += 8 {
		var c byte
		for j := 0; j < 8; j++ {
			c <<= 1
			if bits[i+j] {
				c |= 1
			}
		}
		out = append(out, c)
	}
	for pad := byte(0xEC); len(out) < qrDataCodewords(v); pad ^= 0xEC ^ 0x11 {
		out = append(out, pad)
	}
	return out
}

// qrSplit decoupe les mots de code de donnees en blocs et calcule la correction d'erreur.
func qrSplit(data []byte, v int) (dataBlocks, eccBlocks [][]byte) {
	nb, ecc, raw := qrBlocks[v-1], qrEccPerBlock[v-1], qrRawCodewords[v-1]
	numShort := nb - raw%nb
	shortLen := raw / nb
	div := rsDivisor(ecc)
	k := 0
	for i := 0; i < nb; i++ {
		n := shortLen - ecc
		if i >= numShort {
			n++
		}
		blk := data[k : k+n]
		k += n
		dataBlocks = append(dataBlocks, blk)
		eccBlocks = append(eccBlocks, rsRemainder(blk, div))
	}
	return
}

func qrInterleave(data []byte, v int) []byte {
	dataBlocks, eccBlocks := qrSplit(data, v)
	var out []byte
	maxLen := 0
	for _, b := range dataBlocks {
		if len(b) > maxLen {
			maxLen = len(b)
		}
	}
	for i := 0; i < maxLen; i++ {
		for _, b := range dataBlocks {
			if i < len(b) {
				out = append(out, b[i])
			}
		}
	}
	for i := 0; i < qrEccPerBlock[v-1]; i++ {
		for _, b := range eccBlocks {
			out = append(out, b[i])
		}
	}
	return out
}

// --- Reed-Solomon sur GF(256), polynome 0x11D ---

func gfMul(x, y byte) byte {
	var z byte
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ ((z >> 7) * 0x1D)
		z ^= ((y >> uint(i)) & 1) * x
	}
	return z
}

func rsDivisor(degree int) []byte {
	result := make([]byte, degree)
	result[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			result[j] = gfMul(result[j], root)
			if j+1 < degree {
				result[j] ^= result[j+1]
			}
		}
		root = gfMul(root, 0x02)
	}
	return result
}

func rsRemainder(data, divisor []byte) []byte {
	result := make([]byte, len(divisor))
	for _, b := range data {
		factor := b ^ result[0]
		copy(result, result[1:])
		result[len(result)-1] = 0
		for i := range result {
			result[i] ^= gfMul(divisor[i], factor)
		}
	}
	return result
}
