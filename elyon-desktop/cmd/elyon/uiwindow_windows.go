//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// Nom de l'executable de la fenetre (Flutter) et variables transmises.
const (
	uiExeName   = "elyon_ui.exe"
	uiEnvAddr   = "ELYON_UI_ADDR"
	uiEnvToken  = "ELYON_UI_TOKEN"
	uiEnvPath   = "ELYON_UI_PATH" // pour le developpement : chemin explicite
	uiWndClass  = "FLUTTER_RUNNER_WIN32_WINDOW"
	uiWndTitle  = "Elyon"
	swRestore   = 9
	asfwAny     = ^uintptr(0) // ASFW_ANY
	uiDevSubdir = `ui\build\windows\x64\runner\Release`
)

var (
	procFindWindowW              = user32.NewProc("FindWindowW")
	procShowWindow               = user32.NewProc("ShowWindow")
	procSetForegroundWindowMain  = user32.NewProc("SetForegroundWindow")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procIsIconic                 = user32.NewProc("IsIconic")
)

// errUINotFound : elyon_ui.exe est introuvable.
var errUINotFound = errors.New("fenetre Elyon introuvable (" + uiExeName + ")")

// uiLauncher lance la fenetre Elyon (une seule a la fois) et lui transmet
// l'adresse et le jeton de l'API locale par son environnement.
type uiLauncher struct {
	addr, token string

	mu   sync.Mutex
	proc *os.Process
}

// findUIExe cherche elyon_ui.exe : variable ELYON_UI_PATH, puis a cote
// d'elyon.exe (ui\ ou meme dossier), puis dans le dossier de compilation.
func findUIExe() (string, error) {
	var candidates []string
	if p := os.Getenv(uiEnvPath); p != "" {
		candidates = append(candidates, p)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "ui", uiExeName),
			filepath.Join(dir, uiExeName),
			filepath.Join(dir, uiDevSubdir, uiExeName),
		)
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && fi.Mode().IsRegular() {
			return c, nil
		}
	}
	return "", errUINotFound
}

// Open affiche la fenetre : la remet au premier plan si elle est ouverte,
// sinon la lance.
func (l *uiLauncher) Open() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.proc != nil {
		// Si la fenetre n'est pas encore creee, le processus la montrera.
		focusUIWindow()
		return nil
	}
	path, err := findUIExe()
	if err != nil {
		return err
	}
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	cmd.Env = append(cleanEnv(os.Environ()), uiEnvAddr+"="+l.addr, uiEnvToken+"="+l.token)
	// La fenetre lancee a la suite d'un clic sur l'icone peut passer devant.
	procAllowSetForegroundWindow.Call(asfwAny)
	if err := cmd.Start(); err != nil {
		return err
	}
	l.proc = cmd.Process
	go func(c *exec.Cmd) {
		_ = c.Wait()
		l.mu.Lock()
		if l.proc == c.Process {
			l.proc = nil
		}
		l.mu.Unlock()
	}(cmd)
	return nil
}

// Close ferme la fenetre si elle est ouverte (a l'arret d'Elyon).
func (l *uiLauncher) Close() {
	l.mu.Lock()
	p := l.proc
	l.proc = nil
	l.mu.Unlock()
	if p != nil {
		_ = p.Kill()
	}
}

// cleanEnv retire les variables Elyon heritees (jamais de jeton perime).
func cleanEnv(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		k := strings.ToUpper(kv)
		if strings.HasPrefix(k, uiEnvAddr+"=") || strings.HasPrefix(k, uiEnvToken+"=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func focusUIWindow() bool {
	cls, _ := syscall.UTF16PtrFromString(uiWndClass)
	title, _ := syscall.UTF16PtrFromString(uiWndTitle)
	h, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)))
	if h == 0 {
		return false
	}
	if iconic, _, _ := procIsIconic.Call(h); iconic != 0 {
		procShowWindow.Call(h, swRestore)
	}
	procSetForegroundWindowMain.Call(h)
	return true
}
