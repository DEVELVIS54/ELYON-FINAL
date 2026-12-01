//go:build windows

package clipboard

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Erreurs de l'ecouteur.
var (
	ErrAlreadyStarted = errors.New("clipboard: ecouteur deja demarre")
	ErrNotRunning     = errors.New("clipboard: ecouteur non demarre")
	ErrBusy           = errors.New("clipboard: ecriture deja en attente")
	ErrWriteTimeout   = errors.New("clipboard: delai d'ecriture depasse")
	ErrNothingToWrite = errors.New("clipboard: rien a ecrire")
	ErrClipboardBusy  = errors.New("clipboard: presse-papiers occupe par une autre application")
)

// clipItem est un format a ecrire dans le presse-papiers.
type clipItem struct {
	format uint32
	data   []byte
}

type writeReq struct {
	items  []clipItem
	hashes [][32]byte
	done   chan error
}

// Listener observe le presse-papiers Windows sans polling : une fenetre
// invisible recoit WM_CLIPBOARDUPDATE a chaque changement. Tout le travail sur
// le presse-papiers se fait sur un seul thread dedie.
type Listener struct {
	onChange func(Event)
	echo     *AntiEcho

	mu      sync.Mutex
	hwnd    uintptr
	started bool
	done    chan struct{}
	reqs    chan *writeReq

	// Utilises uniquement par le thread de la boucle de messages.
	lastSeq uint32

	htmlOnce   sync.Once
	htmlFormat uint32
}

// NewListener cree un ecouteur. onChange est appele sur le thread de
// l'ecouteur pour chaque changement local a transmettre : il doit rendre la
// main tres vite (par exemple pousser l'evenement dans un canal) et ne doit
// JAMAIS appeler Write (blocage garanti). echo peut etre nil (verrou de
// 400 ms par defaut).
func NewListener(onChange func(Event), echo *AntiEcho) *Listener {
	if echo == nil {
		echo = NewAntiEcho(0, nil)
	}
	return &Listener{onChange: onChange, echo: echo}
}

// Start demarre l'ecoute. Il rend la main une fois la fenetre creee.
func (l *Listener) Start() error {
	l.mu.Lock()
	if l.started {
		l.mu.Unlock()
		return ErrAlreadyStarted
	}
	l.started = true
	l.done = make(chan struct{})
	l.reqs = make(chan *writeReq, 8)
	l.lastSeq = 0
	l.mu.Unlock()

	ready := make(chan error, 1)
	go l.run(ready)
	if err := <-ready; err != nil {
		l.mu.Lock()
		l.started = false
		l.mu.Unlock()
		return err
	}
	return nil
}

// Stop arrete l'ecoute et attend la fin du thread.
func (l *Listener) Stop() {
	l.mu.Lock()
	hwnd, started, done := l.hwnd, l.started, l.done
	l.mu.Unlock()
	if !started || hwnd == 0 {
		return
	}
	procPostMessageW.Call(hwnd, wmClose, 0, 0)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	l.mu.Lock()
	l.started = false
	l.hwnd = 0
	l.mu.Unlock()
}

// Write remplace le contenu du presse-papiers par un element distant. Le
// verrou anti-echo est arme juste avant l'ecriture. Le texte est normalise et
// le HTML assaini avant d'etre ecrit.
func (l *Listener) Write(text, html []byte) error {
	var items []clipItem
	var hashes [][32]byte
	if text = NormalizeText(text); len(text) > 0 {
		items = append(items, clipItem{cfUnicodeText, utf16Bytes(utf8ToUTF16Z(text))})
		hashes = append(hashes, Fingerprint(text))
	}
	if len(html) > 0 {
		safe, err := SanitizeHTML(html)
		if err != nil {
			return err
		}
		if len(safe) > 0 {
			cfhtml := append(BuildCFHTML(safe), 0)
			items = append(items, clipItem{l.htmlFormatID(), cfhtml})
			hashes = append(hashes, Fingerprint(safe))
		}
	}
	if len(items) == 0 {
		return ErrNothingToWrite
	}
	return l.submit(items, hashes)
}

func (l *Listener) htmlFormatID() uint32 {
	l.htmlOnce.Do(func() { l.htmlFormat = registerFormat("HTML Format") })
	return l.htmlFormat
}

// submit confie une ecriture au thread de la boucle de messages.
func (l *Listener) submit(items []clipItem, hashes [][32]byte) error {
	l.mu.Lock()
	hwnd, started, reqs, done := l.hwnd, l.started, l.reqs, l.done
	l.mu.Unlock()
	if !started || hwnd == 0 {
		return ErrNotRunning
	}
	req := &writeReq{items: items, hashes: hashes, done: make(chan error, 1)}
	select {
	case reqs <- req:
	default:
		return ErrBusy
	}
	if r, _, err := procPostMessageW.Call(hwnd, wmWrite, 0, 0); r == 0 {
		return fmt.Errorf("clipboard: PostMessage: %w", err)
	}
	select {
	case err := <-req.done:
		return err
	case <-done:
		return ErrNotRunning
	case <-time.After(5 * time.Second):
		return ErrWriteTimeout
	}
}

// run est le thread de la boucle de messages.
func (l *Listener) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(l.done)

	hinst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("ElyonClipboardListener")
	wc := wndClassEx{
		cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		lpfnWndProc:   syscall.NewCallback(l.windowProc),
		hInstance:     hinst,
		lpszClassName: className,
	}
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		if errno, ok := err.(syscall.Errno); !ok || errno != errClassAlreadyExists {
			ready <- fmt.Errorf("clipboard: RegisterClassEx: %w", err)
			return
		}
	}
	defer procUnregisterClassW.Call(uintptr(unsafe.Pointer(className)), hinst)

	hwnd, _, err := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(className)),
		0, 0, 0, 0, 0, hwndMessage, 0, hinst, 0)
	if hwnd == 0 {
		ready <- fmt.Errorf("clipboard: CreateWindowEx: %w", err)
		return
	}
	l.mu.Lock()
	l.hwnd = hwnd
	l.mu.Unlock()

	if r, _, err := procAddClipboardFormatListener.Call(hwnd); r == 0 {
		procDestroyWindow.Call(hwnd)
		ready <- fmt.Errorf("clipboard: AddClipboardFormatListener: %w", err)
		return
	}
	ready <- nil

	var m winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 { // 0 = WM_QUIT, -1 = erreur
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (l *Listener) windowProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmClipboardUpdate:
		l.handleUpdate(hwnd)
		return 0
	case wmWrite:
		l.handleWrite(hwnd)
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procRemoveClipboardFormatListener.Call(hwnd)
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

// recoverQuiet evite qu'une panique dans un gestionnaire ne ferme l'application.
// Rien n'est journalise : le contenu du presse-papiers ne doit jamais fuiter.
func recoverQuiet() { _ = recover() }

func (l *Listener) handleUpdate(hwnd uintptr) {
	defer recoverQuiet()
	seq := sequenceNumber()
	if seq == l.lastSeq {
		return
	}
	l.lastSeq = seq

	raw, ok := l.readClipboard(hwnd)
	if !ok {
		return
	}
	ev, ok := EventFromRaw(raw)
	if !ok {
		return
	}
	ev.Seq = seq
	if l.echo.ShouldIgnore(ev.Fingerprint()) {
		return
	}
	if l.onChange != nil {
		l.onChange(ev)
	}
}

func (l *Listener) handleWrite(hwnd uintptr) {
	defer recoverQuiet()
	select {
	case req := <-l.reqs:
		req.done <- l.doWrite(hwnd, req)
	default:
	}
}

// readClipboard lit les formats utiles. Le contenu d'un element sensible n'est
// meme pas lu.
func (l *Listener) readClipboard(hwnd uintptr) (Raw, bool) {
	if !openClipboard(hwnd) {
		return Raw{}, false
	}
	defer procCloseClipboard.Call()

	var raw Raw
	var f uintptr
	for i := 0; i < 512; i++ {
		f, _, _ = procEnumClipboardFormats.Call(f)
		if f == 0 {
			break
		}
		if f < 0xC000 {
			continue // format standard
		}
		name := formatName(uint32(f))
		if name == "" {
			continue
		}
		fm := Format{Name: name}
		if equalFold(name, FormatCanIncludeHistory) || equalFold(name, FormatCanUploadToCloud) {
			fm.Data, _ = clipboardBytes(uint32(f), maxFlagBytes, true)
		}
		raw.Formats = append(raw.Formats, fm)
	}
	if IsSensitive(raw.Formats) {
		return raw, true // EventFromRaw l'ecartera
	}
	if available(cfUnicodeText) {
		if b, ok := clipboardBytes(cfUnicodeText, maxFormatBytes, false); ok {
			raw.Text = utf16ToUTF8(bytesToUTF16(b))
		}
	}
	if htmlID := l.htmlFormatID(); available(htmlID) {
		if b, ok := clipboardBytes(htmlID, maxFormatBytes, false); ok {
			if i := indexByte(b, 0); i >= 0 {
				b = b[:i]
			}
			raw.CFHTML = b
		}
	}
	return raw, true
}

// doWrite remplace le contenu du presse-papiers. Le verrou anti-echo est arme
// avant l'ouverture, pour que les evenements declenches soient reconnus.
func (l *Listener) doWrite(hwnd uintptr, req *writeReq) error {
	if len(req.hashes) > 0 {
		l.echo.Suppress(req.hashes...)
	}
	if !openClipboard(hwnd) {
		return ErrClipboardBusy
	}
	defer procCloseClipboard.Call()
	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("clipboard: EmptyClipboard: %w", err)
	}
	for _, it := range req.items {
		if err := setClipboardBytes(it.format, it.data); err != nil {
			return err
		}
	}
	return nil
}
