package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"testing"
)

func TestSysoIsValidCOFF(t *testing.T) {
	imgs := []iconImage{{16, []byte("png16")}, {256, []byte("png256-data")}}
	res := exeResources(imgs)
	for _, m := range []uint16{machineAMD64, machineI386} {
		f, err := pe.NewFile(bytes.NewReader(buildSyso(m, res)))
		if err != nil {
			t.Fatalf("machine %#x : %v", m, err)
		}
		if f.Machine != m || len(f.Sections) != 1 || f.Sections[0].Name != ".rsrc" {
			t.Fatalf("en-tete incorrect : %+v", f.FileHeader)
		}
		s := f.Sections[0]
		// Une relocation par ressource (2 icones + groupe + version).
		if len(s.Relocs) != len(res) {
			t.Fatalf("%d relocations, %d attendues", len(s.Relocs), len(res))
		}
		if len(f.Symbols) != 1 || f.Symbols[0].SectionNumber != 1 {
			t.Fatalf("symboles : %+v", f.Symbols)
		}
		data, _ := s.Data()
		// Racine : 3 types (RT_ICON, RT_GROUP_ICON, RT_VERSION) tries.
		if n := binary.LittleEndian.Uint16(data[14:]); n != 3 {
			t.Fatalf("%d types", n)
		}
		for i, want := range []uint32{rtIcon, rtGroupIcon, rtVersion} {
			if got := binary.LittleEndian.Uint32(data[16+8*i:]); got != want {
				t.Fatalf("type %d : %d, %d attendu", i, got, want)
			}
		}
		// Chaque entree de donnees pointe vers les octets de la ressource.
		for _, r := range s.Relocs {
			at := r.VirtualAddress
			off := binary.LittleEndian.Uint32(data[at:])
			size := binary.LittleEndian.Uint32(data[at+4:])
			if int(off+size) > len(data) || off%8 != 0 {
				t.Fatalf("donnees hors section ou mal alignees : %d+%d", off, size)
			}
		}
		if !bytes.Contains(data, []byte("png256-data")) {
			t.Fatal("image absente")
		}
	}
}

func TestVersionInfoLayout(t *testing.T) {
	b := exeVersion.bytes()
	if int(binary.LittleEndian.Uint16(b)) != len(b) || len(b)%4 != 0 {
		t.Fatalf("longueur %d / %d", binary.LittleEndian.Uint16(b), len(b))
	}
	if binary.LittleEndian.Uint16(b[2:]) != 52 {
		t.Fatal("VS_FIXEDFILEINFO doit faire 52 octets")
	}
	// Signature de VS_FIXEDFILEINFO apres la cle (6 + 32 octets, aligne a 40).
	if binary.LittleEndian.Uint32(b[40:]) != 0xFEEF04BD {
		t.Fatal("signature VS_FIXEDFILEINFO absente")
	}
	if !bytes.Contains(b, utf16z("Elyon - synchronisation du presse-papiers")) {
		t.Fatal("description absente")
	}
}

func TestGroupIconEntries(t *testing.T) {
	res := groupIcon(1, []iconImage{{16, []byte("a")}, {256, []byte("bbbb")}})
	grp := res[len(res)-1]
	if grp.typ != rtGroupIcon || len(grp.data) != 6+14*2 {
		t.Fatalf("groupe : %+v", grp)
	}
	if grp.data[6] != 16 || grp.data[20] != 0 { // 256 s'ecrit 0
		t.Fatal("tailles mal codees")
	}
	if binary.LittleEndian.Uint16(grp.data[6+12:]) != 1 || binary.LittleEndian.Uint16(grp.data[20+12:]) != 2 {
		t.Fatal("identifiants RT_ICON incorrects")
	}
}

func TestRenderIsOpaqueTileWithBlackMark(t *testing.T) {
	img := render(64)
	c := img.NRGBAAt(32, 32) // centre : entre les deux fleches, fond blanc
	if c.A != 255 {
		t.Fatalf("centre transparent : %+v", c)
	}
	if img.NRGBAAt(0, 0).A != 0 {
		t.Fatal("les coins doivent etre transparents (tuile arrondie)")
	}
	black := 0
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			if p := img.NRGBAAt(x, y); p.A == 255 && p.R < 40 {
				black++
			}
		}
	}
	if black < 300 {
		t.Fatalf("motif trop leger : %d pixels noirs", black)
	}
}
