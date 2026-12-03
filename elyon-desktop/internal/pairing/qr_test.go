package pairing

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/png"
	"math/rand"
	"strings"
	"testing"
)

const goldenURI = "elyon://pair?v=1&ip=192.168.43.1&port=41234&uuid=123e4567-e89b-12d3-a456-426614174000&key=AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8&token=oKGio6SlpqeoqaqrrK2urw"

// Empreinte de la matrice du QR code de goldenURI, verifiee avec un lecteur de
// QR code independant (zbar) lors de la mise au point.
const goldenQRHash = "62ed30a6fc72c439580ffcb35f30d21e476698f1366789c7e1b779eaf063ab0d"

func matrixHash(q *QR) string {
	h := sha256.New()
	for y := 0; y < q.Size; y++ {
		for x := 0; x < q.Size; x++ {
			if q.mods[y][x] {
				h.Write([]byte{1})
			} else {
				h.Write([]byte{0})
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// decodeQR est un decodeur minimal (sans correction d'erreur) : il relit le
// format, retire le masque, relit les mots de code, verifie la correction
// d'erreur de chaque bloc et extrait les octets.
func decodeQR(q *QR) ([]byte, error) {
	v := (q.Size - 17) / 4
	if v < 1 || v > 10 || 17+4*v != q.Size {
		return nil, errors.New("taille invalide")
	}
	read := func(coords [][2]int) int {
		bits := 0
		for i, c := range coords {
			if q.Black(c[0], c[1]) {
				bits |= 1 << uint(i)
			}
		}
		return bits
	}
	var first, second [][2]int
	for i := 0; i <= 5; i++ {
		first = append(first, [2]int{8, i})
	}
	first = append(first, [2]int{8, 7}, [2]int{8, 8}, [2]int{7, 8})
	for i := 9; i < 15; i++ {
		first = append(first, [2]int{14 - i, 8})
	}
	for i := 0; i < 8; i++ {
		second = append(second, [2]int{q.Size - 1 - i, 8})
	}
	for i := 8; i < 15; i++ {
		second = append(second, [2]int{8, q.Size - 15 + i})
	}
	f1, f2 := read(first), read(second)
	if f1 != f2 {
		return nil, errors.New("les deux copies du format different")
	}
	mask := -1
	for m := 0; m < 8; m++ {
		if qrFormatBits(m) == f1 {
			mask = m
		}
	}
	if mask < 0 {
		return nil, errors.New("format invalide")
	}

	b := newQRBuilder(v)
	b.drawFunctionPatterns()

	var bits []bool
	for right := q.Size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < q.Size; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				y := vert
				if ((right + 1) & 2) == 0 {
					y = q.Size - 1 - vert
				}
				if !b.fn[y][x] {
					bits = append(bits, q.Black(x, y) != maskBit(mask, x, y))
				}
			}
		}
	}
	raw := qrRawCodewords[v-1]
	if len(bits) < raw*8 {
		return nil, errors.New("pas assez de modules de donnees")
	}
	cw := make([]byte, raw)
	for i := 0; i < raw*8; i++ {
		if bits[i] {
			cw[i/8] |= 1 << uint(7-i%8)
		}
	}

	nb, ecc := qrBlocks[v-1], qrEccPerBlock[v-1]
	numShort, shortLen := nb-raw%nb, raw/nb
	lens := make([]int, nb)
	maxLen := 0
	for j := range lens {
		lens[j] = shortLen - ecc
		if j >= numShort {
			lens[j]++
		}
		if lens[j] > maxLen {
			maxLen = lens[j]
		}
	}
	dataBlocks := make([][]byte, nb)
	eccBlocks := make([][]byte, nb)
	idx := 0
	for i := 0; i < maxLen; i++ {
		for j := 0; j < nb; j++ {
			if i < lens[j] {
				dataBlocks[j] = append(dataBlocks[j], cw[idx])
				idx++
			}
		}
	}
	for i := 0; i < ecc; i++ {
		for j := 0; j < nb; j++ {
			eccBlocks[j] = append(eccBlocks[j], cw[idx])
			idx++
		}
	}
	div := rsDivisor(ecc)
	var data []byte
	for j := 0; j < nb; j++ {
		if !bytes.Equal(rsRemainder(dataBlocks[j], div), eccBlocks[j]) {
			return nil, errors.New("correction d'erreur incoherente")
		}
		data = append(data, dataBlocks[j]...)
	}

	var stream []bool
	for _, c := range data {
		for i := 7; i >= 0; i-- {
			stream = append(stream, (c>>uint(i))&1 == 1)
		}
	}
	take := func(n int) int {
		val := 0
		for i := 0; i < n; i++ {
			val <<= 1
			if stream[i] {
				val |= 1
			}
		}
		stream = stream[n:]
		return val
	}
	if take(4) != 0x4 {
		return nil, errors.New("mode different de octets")
	}
	n := take(qrCountBits(v))
	out := make([]byte, n)
	for i := range out {
		out[i] = byte(take(8))
	}
	return out, nil
}

func TestQRRoundTripAllLengths(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for n := 0; n <= MaxQRBytes; n++ {
		data := make([]byte, n)
		rng.Read(data)
		q, err := EncodeQR(data)
		if err != nil {
			t.Fatalf("longueur %d: %v", n, err)
		}
		got, err := decodeQR(q)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("longueur %d: decodage incorrect (%v)", n, err)
		}
	}
}

func TestQRVersionBoundaries(t *testing.T) {
	caps := []int{14, 26, 42, 62, 84, 106, 122, 152, 180, 213}
	for i, c := range caps {
		if qrByteCapacity(i+1) != c {
			t.Fatalf("capacite de la version %d: %d, attendu %d", i+1, qrByteCapacity(i+1), c)
		}
		q, err := EncodeQR(make([]byte, c))
		if err != nil || q.Version != i+1 {
			t.Fatalf("%d octets doivent tenir en version %d (obtenu %v, %v)", c, i+1, q, err)
		}
		if i < len(caps)-1 {
			q, err = EncodeQR(make([]byte, c+1))
			if err != nil || q.Version != i+2 {
				t.Fatalf("%d octets doivent passer en version %d", c+1, i+2)
			}
		}
	}
	if _, err := EncodeQR(make([]byte, MaxQRBytes+1)); !errors.Is(err, ErrQRTooLong) {
		t.Fatalf("donnees trop longues: %v", err)
	}
}

func TestQRFunctionPatterns(t *testing.T) {
	for _, v := range []int{1, 2, 5, 7, 9, 10} {
		q, err := EncodeQR(make([]byte, qrByteCapacity(v)))
		if err != nil || q.Version != v {
			t.Fatalf("version %d: %v", v, err)
		}
		n := q.Size
		for _, o := range [][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
			for dy := 0; dy < 7; dy++ {
				for dx := 0; dx < 7; dx++ {
					d := abs(dx - 3)
					if abs(dy-3) > d {
						d = abs(dy - 3)
					}
					if q.Black(o[0]+dx, o[1]+dy) != (d != 2) {
						t.Fatalf("v%d: motif de reperage incorrect en (%d,%d)", v, o[0]+dx, o[1]+dy)
					}
				}
			}
		}
		for i := 8; i < n-8; i++ {
			if q.Black(i, 6) != (i%2 == 0) || q.Black(6, i) != (i%2 == 0) {
				t.Fatalf("v%d: motif de synchronisation incorrect en %d", v, i)
			}
		}
		if !q.Black(8, n-8) {
			t.Fatalf("v%d: module sombre fixe absent", v)
		}
		if v >= 7 {
			want := qrVersionBits(v)
			for i := 0; i < 18; i++ {
				a, b := n-11+i%3, i/3
				if q.Black(a, b) != bit(want, i) || q.Black(b, a) != bit(want, i) {
					t.Fatalf("v%d: information de version incorrecte (bit %d)", v, i)
				}
			}
		}
	}
	if qrFormatBits(0) != 0x5412 {
		t.Fatalf("format niveau M masque 0 = %#x, attendu 0x5412", qrFormatBits(0))
	}
	seen := map[int]bool{}
	for m := 0; m < 8; m++ {
		if seen[qrFormatBits(m)] {
			t.Fatal("deux masques ont le meme format")
		}
		seen[qrFormatBits(m)] = true
	}
}

func TestQRKnownAnswer(t *testing.T) {
	q, err := EncodeQR([]byte(goldenURI))
	if err != nil {
		t.Fatal(err)
	}
	if q.Version != 9 || q.Size != 53 {
		t.Fatalf("version %d taille %d, attendu 9 et 53", q.Version, q.Size)
	}
	if got := matrixHash(q); got != goldenQRHash {
		t.Fatalf("la matrice a change : %s", got)
	}
	q2, _ := EncodeQR([]byte(goldenURI))
	if matrixHash(q2) != goldenQRHash {
		t.Fatal("l'encodage doit etre deterministe")
	}
	other, _ := EncodeQR([]byte(goldenURI + "x"))
	if matrixHash(other) == goldenQRHash {
		t.Fatal("deux contenus differents ne doivent pas donner le meme QR code")
	}
}

func TestReedSolomonKnownAnswer(t *testing.T) {
	// Exemple classique de la norme : "HELLO WORLD", version 1, niveau M.
	data := []byte{32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17}
	want := []byte{196, 35, 39, 119, 235, 215, 231, 226, 93, 23}
	if got := rsRemainder(data, rsDivisor(10)); !bytes.Equal(got, want) {
		t.Fatalf("correction d'erreur %v, attendu %v", got, want)
	}
	if gfMul(0x02, 0x80) != 0x1D || gfMul(0x57, 0x01) != 0x57 || gfMul(0x00, 0x99) != 0 {
		t.Fatal("multiplication dans GF(256) incorrecte")
	}
	if gfMul(0x53, 0xCA) != gfMul(0xCA, 0x53) {
		t.Fatal("la multiplication doit etre commutative")
	}
}

func TestQRRenderPNG(t *testing.T) {
	q, _ := EncodeQR([]byte(goldenURI))
	if _, err := q.PNG(0); err == nil {
		t.Fatal("echelle 0 acceptee")
	}
	if _, err := q.PNG(65); err == nil {
		t.Fatal("echelle 65 acceptee")
	}
	const scale = 4
	data, err := q.PNG(scale)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != (q.Size+8)*scale || img.Bounds().Dy() != (q.Size+8)*scale {
		t.Fatalf("dimensions %v", img.Bounds())
	}
	for y := 0; y < q.Size; y++ {
		for x := 0; x < q.Size; x++ {
			r, _, _, _ := img.At((x+4)*scale+scale/2, (y+4)*scale+scale/2).RGBA()
			if (r == 0) != q.Black(x, y) {
				t.Fatalf("pixel incorrect pour le module (%d,%d)", x, y)
			}
		}
	}
	if r, _, _, _ := img.At(1, 1).RGBA(); r != 0xffff {
		t.Fatal("la zone de silence doit etre blanche")
	}
}

func TestQRRenderText(t *testing.T) {
	q, _ := EncodeQR([]byte(goldenURI))
	for _, dark := range []bool{false, true} {
		lines := strings.Split(strings.TrimSuffix(q.Text(dark), "\n"), "\n")
		total := q.Size + 4
		if len(lines) != (total+1)/2 {
			t.Fatalf("%d lignes, attendu %d", len(lines), (total+1)/2)
		}
		for ly, line := range lines {
			runes := []rune(line)
			if len(runes) != total {
				t.Fatalf("ligne %d : %d caracteres, attendu %d", ly, len(runes), total)
			}
			for x, r := range runes {
				var top, bottom bool
				switch r {
				case '█':
					top, bottom = true, true
				case '▀':
					top = true
				case '▄':
					bottom = true
				case ' ':
				default:
					t.Fatalf("caractere inattendu %q", r)
				}
				if dark {
					top, bottom = !top, !bottom
				}
				if top != q.Black(x-2, 2*ly-2) {
					t.Fatalf("module haut incorrect (%d,%d), sombre=%v", x, ly, dark)
				}
				if 2*ly+1 < total && bottom != q.Black(x-2, 2*ly+1-2) {
					t.Fatalf("module bas incorrect (%d,%d), sombre=%v", x, ly, dark)
				}
			}
		}
	}
}
