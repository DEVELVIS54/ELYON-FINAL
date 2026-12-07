//go:build windows

package tray

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	iconID      = 1
	trayClass   = "ElyonTray"
	qrClass     = "ElyonQR"
	qrModulePx  = 8
	qrQuietZone = 4
)

var (
	// Une seule icone par processus : les procedures de fenetre Win32 sont
	// creees une fois (syscall.NewCallback ne libere jamais ses rappels).
	current   *Tray
	currentMu sync.Mutex
	trayProc  = syscall.NewCallback(func(hwnd, msg, wparam, lparam uintptr) uintptr { return dispatch(hwnd, msg, wparam, lparam, false) })
	qrProc    = syscall.NewCallback(func(hwnd, msg, wparam, lparam uintptr) uintptr { return dispatch(hwnd, msg, wparam, lparam, true) })

	ErrAlreadyRunning = errors.New("tray: une icone est deja active")
)

// Tray est l'icone d'Elyon dans la zone de notification.
type Tray struct {
	cfg Config

	mu        sync.Mutex
	state     State
	hwnd      uintptr
	qrHwnd    uintptr
	qr        QRCode
	qrSize    int
	qrPending bool // un ShowQR attend d'etre traite par la boucle
	qrTitle   string
	notifyT   string
	notifyM   string
	taskbarMs uintptr
	done      chan struct{}
}

func dispatch(hwnd, msg, wparam, lparam uintptr, qrWindow bool) uintptr {
	currentMu.Lock()
	t := current
	currentMu.Unlock()
	if t != nil {
		if qrWindow {
			return t.qrWndProc(hwnd, msg, wparam, lparam)
		}
		return t.wndProc(hwnd, msg, wparam, lparam)
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

// New prepare l'icone sans l'afficher.
func New(cfg Config) *Tray { return &Tray{cfg: cfg, done: make(chan struct{})} }

// Run affiche l'icone et traite les messages Windows jusqu'a Stop. Il doit
// etre appele depuis une seule goroutine ; il verrouille son thread systeme.
func (t *Tray) Run(ready func(error)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.done)

	currentMu.Lock()
	if current != nil {
		currentMu.Unlock()
		if ready != nil {
			ready(ErrAlreadyRunning)
		}
		return ErrAlreadyRunning
	}
	current = t
	currentMu.Unlock()
	defer func() {
		currentMu.Lock()
		current = nil
		currentMu.Unlock()
	}()

	err := t.create()
	if ready != nil {
		ready(err)
	}
	if err != nil {
		return err
	}
	var m winMsg
	for {
		r, _, _ := procGetMessageW.Call(ptrOf(&m), 0, 0, 0)
		if int32(r) <= 0 {
			return nil
		}
		procTranslateMessage.Call(ptrOf(&m))
		procDispatchMessageW.Call(ptrOf(&m))
	}
}

func registerClass(name string, proc uintptr, hInst uintptr, bg uintptr) error {
	wc := wndClassEx{lpfnWndProc: proc, hInstance: hInst, lpszClassName: utf16Ptr(name), hbrBackground: bg}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	wc.hIcon = appIcon(hInst, false)
	wc.hIconSm = appIcon(hInst, true)
	if r, _, e := procRegisterClassExW.Call(ptrOf(&wc)); r == 0 {
		if errno, ok := e.(syscall.Errno); !ok || errno != errClassAlreadyExists {
			return fmt.Errorf("tray: RegisterClassExW: %v", e)
		}
	}
	return nil
}

// appIcon charge l'icone d'Elyon integree a l'executable (petite ou grande
// taille du systeme) ; a defaut, l'icone generique de Windows.
func appIcon(hInst uintptr, small bool) uintptr {
	mx, my := uintptr(smCxIcon), uintptr(smCyIcon)
	if small {
		mx, my = smCxSmIcon, smCySmIcon
	}
	cx, _, _ := procGetSystemMetrics.Call(mx)
	cy, _, _ := procGetSystemMetrics.Call(my)
	if h, _, _ := procLoadImageW.Call(hInst, appIconID, imageIcon, cx, cy, 0); h != 0 {
		return h
	}
	h, _, _ := procLoadIconW.Call(0, idiApplication)
	return h
}

func (t *Tray) create() error {
	hInst, _, _ := procGetModuleHandleW.Call(0)
	white, _, _ := procGetStockObject.Call(whiteBrush)
	if err := registerClass(trayClass, trayProc, hInst, 0); err != nil {
		return err
	}
	if err := registerClass(qrClass, qrProc, hInst, white); err != nil {
		return err
	}
	// Fenetre cachee (jamais affichee) : elle recoit les messages de l'icone et
	// sert de proprietaire au menu.
	hwnd, _, e := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(utf16Ptr(trayClass))),
		uintptr(unsafe.Pointer(utf16Ptr("Elyon"))), wsOverlapped, 0, 0, 0, 0, 0, 0, hInst, 0)
	if hwnd == 0 {
		return fmt.Errorf("tray: CreateWindowExW: %v", e)
	}
	t.taskbarMs, _, _ = procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(utf16Ptr("TaskbarCreated"))))
	t.mu.Lock()
	t.hwnd = hwnd
	t.mu.Unlock()
	if !t.addIcon() {
		procDestroyWindow.Call(hwnd)
		return errors.New("tray: Shell_NotifyIconW a refuse l'icone")
	}
	return nil
}

func (t *Tray) iconData() notifyIconData {
	var nid notifyIconData
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = t.hwnd
	nid.uID = iconID
	return nid
}

func (t *Tray) addIcon() bool {
	t.mu.Lock()
	st := t.state
	t.mu.Unlock()
	nid := t.iconData()
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayIcon
	hInst, _, _ := procGetModuleHandleW.Call(0)
	nid.hIcon = appIcon(hInst, true)
	copyUTF16(nid.szTip[:], Tooltip(st))
	r, _, _ := procShellNotifyIconW.Call(nimAdd, ptrOf(&nid))
	return r != 0
}

func (t *Tray) post(msg uintptr) {
	t.mu.Lock()
	hwnd := t.hwnd
	t.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, msg, 0, 0)
	}
}

// SetState met a jour l'info-bulle et le menu.
func (t *Tray) SetState(s State) {
	t.mu.Lock()
	t.state = s
	t.mu.Unlock()
	t.post(wmUpdate)
}

// State renvoie l'etat affiche.
func (t *Tray) State() State {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}

// Notify affiche une notification Windows (jamais de contenu du presse-papiers).
func (t *Tray) Notify(title, text string) {
	t.mu.Lock()
	t.notifyT, t.notifyM = title, text
	t.mu.Unlock()
	t.post(wmNotify)
}

// ShowQR ouvre (ou remplace) la fenetre du QR code d'appairage.
func (t *Tray) ShowQR(qr QRCode, size int, title string) {
	t.mu.Lock()
	t.qr, t.qrSize, t.qrTitle, t.qrPending = qr, size, title, true
	t.mu.Unlock()
	t.post(wmShowQR)
}

// CloseQR ferme la fenetre du QR code (sans appeler OnQRClosed).
func (t *Tray) CloseQR() { t.post(wmCloseQR) }

// Confirm pose une question oui/non et renvoie true pour oui.
func (t *Tray) Confirm(text string) bool {
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(utf16Ptr(text))),
		uintptr(unsafe.Pointer(utf16Ptr("Elyon"))), mbYesNo|mbIconQuestion|mbSetForeground|mbTopmost)
	return r == idYes
}

// Stop retire l'icone et termine Run.
func (t *Tray) Stop() {
	t.post(wmClose)
	t.mu.Lock()
	started := t.hwnd != 0
	t.mu.Unlock()
	if started {
		<-t.done
	}
}

func (t *Tray) wndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch {
	case msg == wmTrayIcon:
		switch lparam & 0xffff {
		case wmLButtonUp:
			// Clic gauche : ouvrir la fenetre ; clic droit : le menu.
			if t.cfg.OnCommand != nil {
				go t.cfg.OnCommand(CmdOpen)
			}
		case wmRButtonUp, wmContextMenu:
			t.showMenu(hwnd)
		}
		return 0
	case msg == wmUpdate:
		nid := t.iconData()
		nid.uFlags = nifTip
		copyUTF16(nid.szTip[:], Tooltip(t.State()))
		procShellNotifyIconW.Call(nimModify, ptrOf(&nid))
		return 0
	case msg == wmNotify:
		t.mu.Lock()
		title, text := t.notifyT, t.notifyM
		t.mu.Unlock()
		nid := t.iconData()
		nid.uFlags = nifInfo
		nid.dwInfoFlags = niifInfo
		copyUTF16(nid.szInfoTitle[:], title)
		copyUTF16(nid.szInfo[:], text)
		procShellNotifyIconW.Call(nimModify, ptrOf(&nid))
		return 0
	case msg == wmShowQR:
		t.openQRWindow()
		return 0
	case msg == wmCloseQR:
		t.destroyQR()
		return 0
	case t.taskbarMs != 0 && msg == t.taskbarMs:
		t.addIcon() // l'explorateur a redemarre : l'icone doit etre recreee
		return 0
	case msg == wmClose:
		t.destroyQR()
		procDestroyWindow.Call(hwnd)
		return 0
	case msg == wmDestroy:
		nid := t.iconData()
		procShellNotifyIconW.Call(nimDelete, ptrOf(&nid))
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

func (t *Tray) showMenu(hwnd uintptr) {
	h, _, _ := procCreatePopupMenu.Call()
	if h == 0 {
		return
	}
	defer procDestroyMenu.Call(h)
	for _, it := range Menu(t.State()) {
		if it.Separator {
			procAppendMenuW.Call(h, mfSeparator, 0, 0)
			continue
		}
		flags := uintptr(mfString)
		if it.Disabled {
			flags |= mfGrayed
		}
		if it.Checked {
			flags |= mfChecked
		}
		procAppendMenuW.Call(h, flags, uintptr(it.Cmd), uintptr(unsafe.Pointer(utf16Ptr(it.Label))))
	}
	var p point
	procGetCursorPos.Call(ptrOf(&p))
	// SetForegroundWindow est necessaire pour que le menu se ferme quand on
	// clique ailleurs (comportement documente de TrackPopupMenu).
	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(h, tpmRightButton|tpmNoNotify|tpmReturnCmd,
		uintptr(p.x), uintptr(p.y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
	if c := Command(cmd); c != CmdNone && t.cfg.OnCommand != nil {
		go t.cfg.OnCommand(c)
	}
}

func (t *Tray) openQRWindow() {
	t.destroyQR()
	t.mu.Lock()
	size, title, owner := t.qrSize, t.qrTitle, t.hwnd
	t.qrPending = false
	t.mu.Unlock()
	if size <= 0 {
		t.destroyQR()
		return
	}
	px := int32((size + 2*qrQuietZone) * qrModulePx)
	r := rect{0, 0, px, px}
	style := uintptr(wsOverlapped | wsCaption | wsSysMenu)
	procAdjustWindowRectEx.Call(ptrOf(&r), style, 0, wsExTopmost)
	hInst, _, _ := procGetModuleHandleW.Call(0)
	cw := uintptr(cwUseDefault)
	hwnd, _, _ := procCreateWindowExW.Call(wsExTopmost, uintptr(unsafe.Pointer(utf16Ptr(qrClass))),
		uintptr(unsafe.Pointer(utf16Ptr(title))), style, cw, cw,
		uintptr(r.right-r.left), uintptr(r.bottom-r.top), owner, 0, hInst, 0)
	if hwnd == 0 {
		t.destroyQR()
		return
	}
	t.mu.Lock()
	t.qrHwnd = hwnd
	t.mu.Unlock()
	procShowWindow.Call(hwnd, swShow)
	procSetForegroundWindow.Call(hwnd)
}

// destroyQR ferme la fenetre et oublie le QR code (il contient la cle), sauf
// si un nouveau QR code attend d'etre affiche (ShowQR juste apres CloseQR).
func (t *Tray) destroyQR() {
	t.mu.Lock()
	hwnd := t.qrHwnd
	t.qrHwnd = 0
	if !t.qrPending {
		t.qr, t.qrSize = nil, 0
	}
	t.mu.Unlock()
	if hwnd != 0 {
		procDestroyWindow.Call(hwnd)
	}
}

func (t *Tray) qrWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmPaint:
		t.paintQR(hwnd)
		return 0
	case wmClose:
		// Fermeture par l'utilisateur : l'appairage est annule.
		t.destroyQR()
		if t.cfg.OnQRClosed != nil {
			go t.cfg.OnQRClosed()
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

func (t *Tray) paintQR(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, ptrOf(&ps))
	defer procEndPaint.Call(hwnd, ptrOf(&ps))
	if hdc == 0 {
		return
	}
	white, _, _ := procGetStockObject.Call(whiteBrush)
	black, _, _ := procGetStockObject.Call(blackBrush)
	var client rect
	procGetClientRect.Call(hwnd, ptrOf(&client))
	procFillRect.Call(hdc, ptrOf(&client), white)
	t.mu.Lock()
	qr, size := t.qr, t.qrSize
	t.mu.Unlock()
	if qr == nil {
		return
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if !qr.Black(x, y) {
				continue
			}
			r := rect{
				left: int32((x + qrQuietZone) * qrModulePx), top: int32((y + qrQuietZone) * qrModulePx),
				right: int32((x + qrQuietZone + 1) * qrModulePx), bottom: int32((y + qrQuietZone + 1) * qrModulePx),
			}
			procFillRect.Call(hdc, ptrOf(&r), black)
		}
	}
}
