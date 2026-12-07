package main

// Ecriture d'un fichier objet COFF (.syso) contenant une section .rsrc :
// l'editeur de liens de Go l'integre a l'executable Windows. Ressources
// produites : RT_ICON (une par taille), RT_GROUP_ICON 1 (icone de
// l'executable, aussi chargee par la zone de notification) et RT_VERSION 1.
//
// Format : Microsoft PE/COFF, sections « Resource Directory Table » et
// « COFF Relocations » ; les adresses des donnees sont relogees par rapport
// au symbole de la section (IMAGE_REL_AMD64_ADDR32NB / IMAGE_REL_I386_DIR32NB).

import (
	"bytes"
	"encoding/binary"
	"sort"
	"unicode/utf16"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtVersion   = 16

	machineAMD64 = 0x8664
	machineI386  = 0x14c

	relAMD64Addr32NB = 3
	relI386Dir32NB   = 7

	langNeutral = 0
)

type resource struct {
	typ, id uint16
	data    []byte
}

type iconImage struct {
	size int
	png  []byte
}

// groupIcon construit les ressources RT_ICON (identifiants 1..n) et le
// RT_GROUP_ICON qui les reference.
func groupIcon(id uint16, imgs []iconImage) []resource {
	var res []resource
	var grp bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&grp, le, [3]uint16{0, 1, uint16(len(imgs))})
	for i, im := range imgs {
		w := byte(im.size)
		if im.size >= 256 {
			w = 0
		}
		grp.Write([]byte{w, w, 0, 0})
		binary.Write(&grp, le, uint16(1))
		binary.Write(&grp, le, uint16(32))
		binary.Write(&grp, le, uint32(len(im.png)))
		binary.Write(&grp, le, uint16(i+1))
		res = append(res, resource{rtIcon, uint16(i + 1), im.png})
	}
	return append(res, resource{rtGroupIcon, id, grp.Bytes()})
}

// versionInfo construit un VS_VERSIONINFO.
type versionInfo struct {
	major, minor, patch uint16
	strings             [][2]string // cle, valeur
	lang, codepage      uint16
}

func (v versionInfo) bytes() []byte {
	le := binary.LittleEndian
	var fixed bytes.Buffer
	ms := uint32(v.major)<<16 | uint32(v.minor)
	ls := uint32(v.patch) << 16
	binary.Write(&fixed, le, []uint32{
		0xFEEF04BD, 0x00010000, ms, ls, ms, ls,
		0x3F, 0, 0x40004, 1, 0, 0, 0,
	})
	var strs [][]byte
	for _, kv := range v.strings {
		val := utf16z(kv[1])
		strs = append(strs, verNode(kv[0], 1, val, uint16(len(val)/2), nil))
	}
	table := verNode(hex4(v.lang)+hex4(v.codepage), 1, nil, 0, strs)
	sfi := verNode("StringFileInfo", 1, nil, 0, [][]byte{table})
	var tr bytes.Buffer
	binary.Write(&tr, le, [2]uint16{v.lang, v.codepage})
	vfi := verNode("VarFileInfo", 1, nil, 0, [][]byte{verNode("Translation", 0, tr.Bytes(), 4, nil)})
	return verNode("VS_VERSION_INFO", 0, fixed.Bytes(), uint16(fixed.Len()), [][]byte{sfi, vfi})
}

func hex4(n uint16) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[n>>12&15], digits[n>>8&15], digits[n>>4&15], digits[n&15]})
}

func utf16z(s string) []byte {
	u := append(utf16.Encode([]rune(s)), 0)
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b
}

func pad4(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

// verNode : wLength, wValueLength, wType, szKey, alignement, valeur,
// alignement, enfants.
func verNode(key string, typ uint16, value []byte, valueLen uint16, children [][]byte) []byte {
	var b bytes.Buffer
	b.Write([]byte{0, 0}) // wLength, ecrit a la fin
	binary.Write(&b, binary.LittleEndian, valueLen)
	binary.Write(&b, binary.LittleEndian, typ)
	b.Write(utf16z(key))
	pad4(&b)
	b.Write(value)
	for _, c := range children {
		pad4(&b)
		b.Write(c)
	}
	out := b.Bytes()
	binary.LittleEndian.PutUint16(out, uint16(len(out)))
	return out
}

// buildSyso assemble les ressources dans un objet COFF pour machine.
func buildSyso(machine uint16, resources []resource) []byte {
	le := binary.LittleEndian
	// Arbre a trois niveaux : type -> identifiant -> langue.
	byType := map[uint16][]resource{}
	var types []uint16
	for _, r := range resources {
		if _, ok := byType[r.typ]; !ok {
			types = append(types, r.typ)
		}
		byType[r.typ] = append(byType[r.typ], r)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	for _, t := range types {
		rs := byType[t]
		sort.Slice(rs, func(i, j int) bool { return rs[i].id < rs[j].id })
	}

	const dirSize, entrySize, dataEntrySize = 16, 8, 16
	// Tailles : racine, un repertoire par type, un repertoire par ressource.
	off := dirSize + entrySize*len(types)
	typeDirOff := map[uint16]int{}
	for _, t := range types {
		typeDirOff[t] = off
		off += dirSize + entrySize*len(byType[t])
	}
	nameDirOff := map[[2]uint16]int{}
	for _, t := range types {
		for _, r := range byType[t] {
			nameDirOff[[2]uint16{t, r.id}] = off
			off += dirSize + entrySize // une langue
		}
	}
	dataEntryOff := map[[2]uint16]int{}
	for _, t := range types {
		for _, r := range byType[t] {
			dataEntryOff[[2]uint16{t, r.id}] = off
			off += dataEntrySize
		}
	}
	dataOff := map[[2]uint16]int{}
	for _, t := range types {
		for _, r := range byType[t] {
			off = (off + 7) &^ 7
			dataOff[[2]uint16{t, r.id}] = off
			off += len(r.data)
		}
	}
	sec := make([]byte, (off+3)&^3)

	dir := func(at, n int) int {
		le.PutUint16(sec[at+14:], uint16(n)) // NumberOfIdEntries
		return at + dirSize
	}
	entry := func(at int, id uint16, target int, subdir bool) {
		le.PutUint32(sec[at:], uint32(id))
		v := uint32(target)
		if subdir {
			v |= 0x80000000
		}
		le.PutUint32(sec[at+4:], v)
	}
	p := dir(0, len(types))
	for i, t := range types {
		entry(p+i*entrySize, t, typeDirOff[t], true)
		q := dir(typeDirOff[t], len(byType[t]))
		for j, r := range byType[t] {
			k := [2]uint16{t, r.id}
			entry(q+j*entrySize, r.id, nameDirOff[k], true)
			l := dir(nameDirOff[k], 1)
			entry(l, langNeutral, dataEntryOff[k], false)
		}
	}
	var relocs []uint32 // positions des champs OffsetToData
	for _, t := range types {
		for _, r := range byType[t] {
			k := [2]uint16{t, r.id}
			de := dataEntryOff[k]
			le.PutUint32(sec[de:], uint32(dataOff[k]))
			le.PutUint32(sec[de+4:], uint32(len(r.data)))
			relocs = append(relocs, uint32(de))
			copy(sec[dataOff[k]:], r.data)
		}
	}

	// Fichier : en-tete (20) + en-tete de section (40) + donnees +
	// relocations (10 chacune) + table des symboles (18) + table des chaines.
	const fileHdr, secHdr, relSize, symSize = 20, 40, 10, 18
	rawPtr := fileHdr + secHdr
	relPtr := rawPtr + len(sec)
	symPtr := relPtr + relSize*len(relocs)
	relType := uint16(relAMD64Addr32NB)
	chars := uint16(0x0004) // IMAGE_FILE_LINE_NUMS_STRIPPED
	if machine == machineI386 {
		relType = relI386Dir32NB
		chars |= 0x0100 // IMAGE_FILE_32BIT_MACHINE
	}

	var out bytes.Buffer
	binary.Write(&out, le, machine)
	binary.Write(&out, le, uint16(1)) // une section
	binary.Write(&out, le, uint32(0)) // date
	binary.Write(&out, le, uint32(symPtr))
	binary.Write(&out, le, uint32(1)) // un symbole
	binary.Write(&out, le, uint16(0)) // pas d'en-tete optionnel
	binary.Write(&out, le, chars)

	out.Write([]byte(".rsrc\x00\x00\x00"))
	binary.Write(&out, le, []uint32{0, 0, uint32(len(sec)), uint32(rawPtr), uint32(relPtr), 0})
	binary.Write(&out, le, uint16(len(relocs)))
	binary.Write(&out, le, uint16(0))
	binary.Write(&out, le, uint32(0x40000040)) // donnees initialisees, lecture

	out.Write(sec)
	for _, r := range relocs {
		binary.Write(&out, le, r)
		binary.Write(&out, le, uint32(0)) // symbole 0 : la section
		binary.Write(&out, le, relType)
	}
	out.Write([]byte(".rsrc\x00\x00\x00"))
	binary.Write(&out, le, uint32(0)) // valeur
	binary.Write(&out, le, int16(1))  // section 1
	binary.Write(&out, le, uint16(0)) // type
	out.WriteByte(3)                  // IMAGE_SYM_CLASS_STATIC
	out.WriteByte(0)                  // pas de symbole auxiliaire
	binary.Write(&out, le, uint32(4)) // table des chaines vide
	return out.Bytes()
}
