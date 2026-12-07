//go:build windows

package tray

import (
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	ofnNoChangeDir       = 0x00000008
	ofnHideReadOnly      = 0x00000004
	ofnPathMustExist     = 0x00000800
	ofnFileMustExist     = 0x00001000
	ofnExplorer          = 0x00080000
	ofnDontAddToRecent   = 0x02000000
	coinitApartment      = 0x2
	coinitDisableOle1DDE = 0x4
	maxPathChars         = 32768
)

var (
	comdlg32             = syscall.NewLazyDLL("comdlg32.dll")
	ole32                = syscall.NewLazyDLL("ole32.dll")
	procGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")
	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32.NewProc("CoUninitialize")
	openFileMu           sync.Mutex
)

// openFileName correspond a OPENFILENAMEW.
type openFileName struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

// OpenFile ouvre la boite de dialogue Windows de choix d'un fichier et
// renvoie le chemin choisi (false si l'utilisateur annule). Une seule boite
// a la fois : un second appel pendant qu'elle est ouverte renvoie false.
func (t *Tray) OpenFile(title string) (string, bool) {
	if !openFileMu.TryLock() {
		return "", false
	}
	defer openFileMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if r, _, _ := procCoInitializeEx.Call(0, coinitApartment|coinitDisableOle1DDE); int32(r) >= 0 {
		defer procCoUninitialize.Call()
	}
	buf := make([]uint16, maxPathChars)
	// UTF16FromString refuse les zeros internes : le filtre est encode a la main.
	filter := append(utf16.Encode([]rune("Tous les fichiers\x00*.*\x00")), 0)
	ofn := openFileName{
		lpstrFilter: &filter[0],
		lpstrFile:   &buf[0],
		nMaxFile:    uint32(len(buf)),
		lpstrTitle:  utf16Ptr(title),
		flags:       ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnHideReadOnly | ofnDontAddToRecent,
	}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	r, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	runtime.KeepAlive(filter)
	runtime.KeepAlive(buf)
	if r == 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}
