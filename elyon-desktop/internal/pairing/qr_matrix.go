package pairing

// --- construction de la matrice ---

type qrBuilder struct {
	version int
	size    int
	mods    [][]bool
	fn      [][]bool // modules fonctionnels (motifs fixes)
}

func newQRBuilder(v int) *qrBuilder {
	size := 17 + 4*v
	b := &qrBuilder{version: v, size: size}
	b.mods = make([][]bool, size)
	b.fn = make([][]bool, size)
	for i := range b.mods {
		b.mods[i] = make([]bool, size)
		b.fn[i] = make([]bool, size)
	}
	return b
}

func (b *qrBuilder) setFn(x, y int, dark bool) {
	b.mods[y][x] = dark
	b.fn[y][x] = true
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

func (b *qrBuilder) drawFunctionPatterns() {
	for i := 0; i < b.size; i++ {
		b.setFn(6, i, i%2 == 0)
		b.setFn(i, 6, i%2 == 0)
	}
	b.drawFinder(3, 3)
	b.drawFinder(b.size-4, 3)
	b.drawFinder(3, b.size-4)
	pos := qrAlignment[b.version-1]
	for i := range pos {
		for j := range pos {
			if (i == 0 && j == 0) || (i == 0 && j == len(pos)-1) || (i == len(pos)-1 && j == 0) {
				continue
			}
			b.drawAlignment(pos[i], pos[j])
		}
	}
	b.drawFormatBits(0) // reserve la place ; reecrit avec le bon masque ensuite
	b.drawVersion()
}

func (b *qrBuilder) drawFinder(cx, cy int) {
	for dy := -4; dy <= 4; dy++ {
		for dx := -4; dx <= 4; dx++ {
			dist := abs(dx)
			if abs(dy) > dist {
				dist = abs(dy)
			}
			x, y := cx+dx, cy+dy
			if x >= 0 && x < b.size && y >= 0 && y < b.size {
				b.setFn(x, y, dist != 2 && dist != 4)
			}
		}
	}
}

func (b *qrBuilder) drawAlignment(cx, cy int) {
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			dist := abs(dx)
			if abs(dy) > dist {
				dist = abs(dy)
			}
			b.setFn(cx+dx, cy+dy, dist != 1)
		}
	}
}

func bit(v, i int) bool { return (v>>uint(i))&1 == 1 }

// qrFormatBits renvoie les 15 bits d'information de format (niveau M).
func qrFormatBits(mask int) int {
	data := (0 << 3) | mask // niveau M = 00
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	return ((data << 10) | rem) ^ 0x5412
}

func (b *qrBuilder) drawFormatBits(mask int) {
	bits := qrFormatBits(mask)
	for i := 0; i <= 5; i++ {
		b.setFn(8, i, bit(bits, i))
	}
	b.setFn(8, 7, bit(bits, 6))
	b.setFn(8, 8, bit(bits, 7))
	b.setFn(7, 8, bit(bits, 8))
	for i := 9; i < 15; i++ {
		b.setFn(14-i, 8, bit(bits, i))
	}
	for i := 0; i < 8; i++ {
		b.setFn(b.size-1-i, 8, bit(bits, i))
	}
	for i := 8; i < 15; i++ {
		b.setFn(8, b.size-15+i, bit(bits, i))
	}
	b.setFn(8, b.size-8, true) // module sombre fixe
}

func qrVersionBits(v int) int {
	rem := v
	for i := 0; i < 12; i++ {
		rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
	}
	return (v << 12) | rem
}

func (b *qrBuilder) drawVersion() {
	if b.version < 7 {
		return
	}
	bits := qrVersionBits(b.version)
	for i := 0; i < 18; i++ {
		dark := bit(bits, i)
		a := b.size - 11 + i%3
		c := i / 3
		b.setFn(a, c, dark)
		b.setFn(c, a, dark)
	}
}

func (b *qrBuilder) drawCodewords(data []byte) {
	i := 0
	for right := b.size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < b.size; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				upward := ((right + 1) & 2) == 0
				y := vert
				if upward {
					y = b.size - 1 - vert
				}
				if !b.fn[y][x] && i < len(data)*8 {
					b.mods[y][x] = bit(int(data[i>>3]), 7-(i&7))
					i++
				}
			}
		}
	}
}

func maskBit(mask, x, y int) bool {
	switch mask {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (x/3+y/2)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	default:
		return ((x+y)%2+x*y%3)%2 == 0
	}
}

func (b *qrBuilder) applyMask(mask int) {
	for y := 0; y < b.size; y++ {
		for x := 0; x < b.size; x++ {
			if !b.fn[y][x] && maskBit(mask, x, y) {
				b.mods[y][x] = !b.mods[y][x]
			}
		}
	}
}

// penalty calcule le score de penalite standard (regles 1 a 4).
func (b *qrBuilder) penalty() int {
	n := b.size
	score := 0
	line := func(get func(i int) bool) {
		run := 1
		for i := 1; i < n; i++ {
			if get(i) == get(i-1) {
				run++
				continue
			}
			if run >= 5 {
				score += 3 + run - 5
			}
			run = 1
		}
		if run >= 5 {
			score += 3 + run - 5
		}
		// Regle 3 : motif 1:1:3:1:1 entoure de 4 modules clairs.
		pat := [11]bool{true, false, true, true, true, false, true, false, false, false, false}
		rev := [11]bool{false, false, false, false, true, false, true, true, true, false, true}
		for i := 0; i+11 <= n; i++ {
			m1, m2 := true, true
			for k := 0; k < 11; k++ {
				if get(i+k) != pat[k] {
					m1 = false
				}
				if get(i+k) != rev[k] {
					m2 = false
				}
			}
			if m1 {
				score += 40
			}
			if m2 {
				score += 40
			}
		}
	}
	for y := 0; y < n; y++ {
		y := y
		line(func(i int) bool { return b.mods[y][i] })
	}
	for x := 0; x < n; x++ {
		x := x
		line(func(i int) bool { return b.mods[i][x] })
	}
	// Regle 2 : blocs 2x2 de meme couleur.
	for y := 0; y+1 < n; y++ {
		for x := 0; x+1 < n; x++ {
			c := b.mods[y][x]
			if c == b.mods[y][x+1] && c == b.mods[y+1][x] && c == b.mods[y+1][x+1] {
				score += 3
			}
		}
	}
	// Regle 4 : equilibre noir/blanc.
	dark := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if b.mods[y][x] {
				dark++
			}
		}
	}
	total := n * n
	k := (abs(dark*20-total*10) + total - 1) / total
	score += (k - 1) * 10
	return score
}
