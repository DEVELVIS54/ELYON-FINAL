//go:build windows

package store

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"elyon/internal/crypto"
)

const cryptProtectUIForbidden = 0x1

var (
	crypt32                = syscall.NewLazyDLL("crypt32.dll")
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtectData   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	procLocalFree          = kernel32.NewProc("LocalFree")
)

// dataBlob correspond a la structure DATA_BLOB de Windows.
type dataBlob struct {
	cbData uint32
	pbData *byte
}

func newBlob(b []byte) *dataBlob {
	if len(b) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{cbData: uint32(len(b)), pbData: &b[0]}
}

// takeAndFree copie le contenu d'un blob alloue par Windows, l'efface (il peut
// contenir un secret en clair) puis libere la memoire.
func (b *dataBlob) takeAndFree() []byte {
	if b.pbData == nil || b.cbData == 0 {
		return nil
	}
	src := unsafe.Slice(b.pbData, int(b.cbData))
	out := make([]byte, len(src))
	copy(out, src)
	crypto.Zeroize(src)
	procLocalFree.Call(uintptr(unsafe.Pointer(b.pbData)))
	return out
}

// dpapi protege les secrets avec les cles du profil Windows de l'utilisateur
// courant (CryptProtectData). Les blobs ne sont dechiffrables que par le meme
// utilisateur sur la meme machine.
type dpapi struct{}

func newDefaultProtector() (Protector, error) { return dpapi{}, nil }

func (dpapi) Protect(plaintext, entropy []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, errors.New("dpapi: donnees vides")
	}
	in := newBlob(plaintext)
	ent := newBlob(entropy)
	var out dataBlob
	r, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(in)), 0, uintptr(unsafe.Pointer(ent)), 0, 0,
		cryptProtectUIForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, fmt.Errorf("dpapi: CryptProtectData: %w", err)
	}
	return out.takeAndFree(), nil
}

func (dpapi) Unprotect(blob, entropy []byte) ([]byte, error) {
	if len(blob) == 0 {
		return nil, errors.New("dpapi: blob vide")
	}
	in := newBlob(blob)
	ent := newBlob(entropy)
	var out dataBlob
	r, _, err := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(in)), 0, uintptr(unsafe.Pointer(ent)), 0, 0,
		cryptProtectUIForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, fmt.Errorf("dpapi: CryptUnprotectData: %w", err)
	}
	return out.takeAndFree(), nil
}
