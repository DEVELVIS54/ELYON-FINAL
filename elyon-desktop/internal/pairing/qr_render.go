package pairing

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
)

// --- rendu ---

// PNG dessine le QR code (zone de silence de 4 modules) avec scale pixels par module.
func (q *QR) PNG(scale int) ([]byte, error) {
	if scale < 1 || scale > 64 {
		return nil, errors.New("pairing: echelle PNG invalide (1 a 64)")
	}
	const quiet = 4
	px := (q.Size + 2*quiet) * scale
	img := image.NewGray(image.Rect(0, 0, px, px))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	for y := 0; y < q.Size; y++ {
		for x := 0; x < q.Size; x++ {
			if !q.mods[y][x] {
				continue
			}
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					img.SetGray((x+quiet)*scale+dx, (y+quiet)*scale+dy, color.Gray{Y: 0})
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Text dessine le QR code avec des demi-blocs Unicode (deux lignes de modules
// par ligne de texte). darkTerminal=true pour un terminal a fond sombre.
func (q *QR) Text(darkTerminal bool) string {
	const quiet = 2
	get := func(x, y int) bool {
		black := q.Black(x-quiet, y-quiet)
		if darkTerminal {
			return !black // texte clair = module blanc sur fond sombre
		}
		return black
	}
	var sb strings.Builder
	total := q.Size + 2*quiet
	for y := 0; y < total; y += 2 {
		for x := 0; x < total; x++ {
			top, bottom := get(x, y), get(x, y+1)
			switch {
			case top && bottom:
				sb.WriteString("█")
			case top:
				sb.WriteString("▀")
			case bottom:
				sb.WriteString("▄")
			default:
				sb.WriteString(" ")
			}
		}
		sb.WriteString("\n")
	}
	return sb.String()
}
