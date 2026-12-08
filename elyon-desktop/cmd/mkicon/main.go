// Commande mkicon : dessine l'icone d'Elyon (cahier des charges 3.8 : motif du
// presse-papiers avec deux fleches de synchronisation, noir sur une tuile
// blanche arrondie) et ecrit assets/elyon.ico (16 a 256 px) et
// assets/elyon.png (512 px). Bibliotheque standard uniquement.
//
// Le trace reprend celui du logo de la fenetre (grille de 24 x 24) :
// contour du presse-papiers, pince pleine, fleche vers la droite en haut,
// fleche vers la gauche en bas.
//
//	go run ./cmd/mkicon            (depuis elyon-desktop)
//
// Avec -android, ecrit aussi les icones de l'application Android (meme
// tuile, cinq densites) et la copie 512 px des ressources Flutter :
//
//	go run ./cmd/mkicon -android ../elyon-mobile
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

type pt struct{ x, y float64 }

type seg struct{ a, b pt }

// Geometrie du logo, en unites de la grille 24 x 24.
var (
	strokeHalf = 0.8 // trait de 1,6 unite (2 dans le SVG, affine pour les grandes tailles)
	segments   []seg
	clipRect   = [4]float64{8, 2, 16, 6} // pince : rectangle plein, coins de rayon 1
	clipRadius = 1.0
)

func init() {
	// Contour du presse-papiers, ouvert en haut entre x=8 et x=16.
	path := []pt{{16, 4}, {18, 4}}
	path = append(path, arc(pt{18, 6}, 2, -90, 0)...)
	path = append(path, pt{20, 20})
	path = append(path, arc(pt{18, 20}, 2, 0, 90)...)
	path = append(path, pt{6, 22})
	path = append(path, arc(pt{6, 20}, 2, 90, 180)...)
	path = append(path, pt{4, 6})
	path = append(path, arc(pt{6, 6}, 2, 180, 270)...)
	path = append(path, pt{8, 4})
	addPolyline(path)
	// Fleche du haut (vers la droite) et fleche du bas (vers la gauche).
	addPolyline([]pt{{9, 12}, {15, 12}})
	addPolyline([]pt{{13, 10}, {15, 12}, {13, 14}})
	addPolyline([]pt{{15, 16}, {9, 16}})
	addPolyline([]pt{{11, 14}, {9, 16}, {11, 18}})
}

func arc(c pt, r, from, to float64) []pt {
	const steps = 12
	out := make([]pt, 0, steps)
	for i := 1; i <= steps; i++ {
		a := (from + (to-from)*float64(i)/steps) * math.Pi / 180
		out = append(out, pt{c.x + r*math.Cos(a), c.y + r*math.Sin(a)})
	}
	return out
}

func addPolyline(p []pt) {
	for i := 1; i < len(p); i++ {
		segments = append(segments, seg{p[i-1], p[i]})
	}
}

func distSeg(p pt, s seg) float64 {
	dx, dy := s.b.x-s.a.x, s.b.y-s.a.y
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = math.Max(0, math.Min(1, ((p.x-s.a.x)*dx+(p.y-s.a.y)*dy)/l2))
	}
	ex, ey := p.x-(s.a.x+t*dx), p.y-(s.a.y+t*dy)
	return math.Hypot(ex, ey)
}

// sdRoundRect : distance signee a un rectangle aux coins arrondis.
func sdRoundRect(p pt, r [4]float64, rad float64) float64 {
	cx, cy := (r[0]+r[2])/2, (r[1]+r[3])/2
	hx, hy := (r[2]-r[0])/2-rad, (r[3]-r[1])/2-rad
	qx, qy := math.Abs(p.x-cx)-hx, math.Abs(p.y-cy)-hy
	out := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	return out + math.Min(math.Max(qx, qy), 0) - rad
}

// inMark indique si un point (grille 24) est noir.
func inMark(p pt) bool {
	if sdRoundRect(p, clipRect, clipRadius) <= 0 {
		return true
	}
	for _, s := range segments {
		if distSeg(p, s) <= strokeHalf {
			return true
		}
	}
	return false
}

// render dessine l'icone en size x size pixels (sur-echantillonnage 4 x 4).
func render(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	s := float64(size)
	// Tuile blanche arrondie, bord gris fin pour rester visible sur fond clair.
	margin := s * 0.03
	tile := [4]float64{margin, margin, s - margin, s - margin}
	tileR := s * 0.2
	border := math.Max(1, s/64)
	// Le motif occupe 70 % de la tuile, centre (la grille 24 va de 4 a 22 en
	// hauteur et de 4 a 20 en largeur : on centre la boite 2..22).
	markScale := s * 0.70 / 20
	ox := s/2 - 12*markScale
	oy := s/2 - 12*markScale
	const ss = 4
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var inTile, inBorder, black int
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					p := pt{float64(x) + (float64(sx)+0.5)/ss, float64(y) + (float64(sy)+0.5)/ss}
					d := sdRoundRect(p, tile, tileR)
					if d > 0 {
						continue
					}
					inTile++
					if d > -border {
						inBorder++
						continue
					}
					if inMark(pt{(p.x - ox) / markScale, (p.y - oy) / markScale}) {
						black++
					}
				}
			}
			if inTile == 0 {
				continue
			}
			n := float64(inTile)
			white := n - float64(inBorder) - float64(black)
			// Gris du bord : #A1A1AA ; motif : noir ; fond : blanc.
			r := (white*255 + float64(inBorder)*0xA1) / n
			g := (white*255 + float64(inBorder)*0xA1) / n
			b := (white*255 + float64(inBorder)*0xAA) / n
			img.SetNRGBA(x, y, color.NRGBA{uint8(r + 0.5), uint8(g + 0.5), uint8(b + 0.5), uint8(255*n/(ss*ss) + 0.5)})
		}
	}
	return img
}

var iconSizes = []int{16, 20, 24, 32, 40, 48, 64, 128, 256}

// renderIcons dessine toutes les tailles en PNG.
func renderIcons() ([]iconImage, error) {
	var out []iconImage
	for _, sz := range iconSizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, render(sz)); err != nil {
			return nil, err
		}
		out = append(out, iconImage{sz, buf.Bytes()})
	}
	return out, nil
}

// encodeICO assemble des images PNG dans un fichier .ico (format accepte
// par Windows Vista et suivants pour toutes les tailles).
func encodeICO(imgs []iconImage) []byte {
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, [3]uint16{0, 1, uint16(len(imgs))})
	offset := 6 + 16*len(imgs)
	for _, im := range imgs {
		w := byte(im.size)
		if im.size >= 256 {
			w = 0
		}
		out.Write([]byte{w, w, 0, 0})
		binary.Write(&out, binary.LittleEndian, uint16(1))  // plans
		binary.Write(&out, binary.LittleEndian, uint16(32)) // bits par pixel
		binary.Write(&out, binary.LittleEndian, uint32(len(im.png)))
		binary.Write(&out, binary.LittleEndian, uint32(offset))
		offset += len(im.png)
	}
	for _, im := range imgs {
		out.Write(im.png)
	}
	return out.Bytes()
}

// version d'Elyon inscrite dans elyon.exe (a garder egale a appVersion).
var exeVersion = versionInfo{
	major: 0, minor: 6, patch: 0,
	lang: 0x040c, codepage: 0x04b0,
	strings: [][2]string{
		{"CompanyName", "Elyon"},
		{"FileDescription", "Elyon - synchronisation du presse-papiers"},
		{"FileVersion", "0.6.0"},
		{"InternalName", "elyon"},
		{"LegalCopyright", "Copyright (C) 2026 Elyon"},
		{"OriginalFilename", "elyon.exe"},
		{"ProductName", "Elyon"},
		{"ProductVersion", "0.6.0"},
	},
}

func exeResources(imgs []iconImage) []resource {
	res := groupIcon(1, imgs)
	return append(res, resource{rtVersion, 1, exeVersion.bytes()})
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func main() {
	dir := flag.String("dir", "assets", "dossier de sortie de elyon.ico et elyon.png")
	syso := flag.String("syso", "cmd/elyon", "dossier des ressources Windows d'elyon.exe (.syso)")
	android := flag.String("android", "", "dossier du projet elyon-mobile (icones de l'APK), facultatif")
	flag.Parse()
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		fail(err)
	}
	imgs, err := renderIcons()
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(*dir, "elyon.ico"), encodeICO(imgs), 0o644); err != nil {
		fail(err)
	}
	var big bytes.Buffer
	if err := png.Encode(&big, render(512)); err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(*dir, "elyon.png"), big.Bytes(), 0o644); err != nil {
		fail(err)
	}
	res := exeResources(imgs)
	for name, machine := range map[string]uint16{
		"rsrc_windows_amd64.syso": machineAMD64,
		"rsrc_windows_386.syso":   machineI386,
	} {
		if err := os.WriteFile(filepath.Join(*syso, name), buildSyso(machine, res), 0o644); err != nil {
			fail(err)
		}
	}
	fmt.Println("ecrit : elyon.ico, elyon.png et les ressources .syso d'elyon.exe")
	if *android != "" {
		if err := writeAndroid(*android, big.Bytes()); err != nil {
			fail(err)
		}
		fmt.Println("ecrit : icones Android (mipmap-*/ic_launcher.png) et assets/icons/elyon.png")
	}
}

// androidDensities : taille de l'icone de lanceur (48 dp) par densite.
var androidDensities = []struct {
	dir  string
	size int
}{
	{"mipmap-mdpi", 48}, {"mipmap-hdpi", 72}, {"mipmap-xhdpi", 96},
	{"mipmap-xxhdpi", 144}, {"mipmap-xxxhdpi", 192},
}

// writeAndroid ecrit les icones de l'APK. Android 8 et plus affiche l'icone
// adaptative (res/mipmap-anydpi-v26, vectorielle, meme trace) ; ces PNG
// servent aux lanceurs qui ne la gerent pas et a la fiche de l'application.
func writeAndroid(project string, png512 []byte) error {
	res := filepath.Join(project, "android", "app", "src", "main", "res")
	for _, d := range androidDensities {
		var b bytes.Buffer
		if err := png.Encode(&b, render(d.size)); err != nil {
			return err
		}
		dir := filepath.Join(res, d.dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "ic_launcher.png"), b.Bytes(), 0o644); err != nil {
			return err
		}
	}
	icons := filepath.Join(project, "assets", "icons")
	if err := os.MkdirAll(icons, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(icons, "elyon.png"), png512, 0o644)
}
