//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	stdnet "net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"elyon/internal/clipboard"
	"elyon/internal/config"
	"elyon/internal/history"
	"elyon/internal/net"
	"elyon/internal/pairing"
	"elyon/internal/protocol"
	"elyon/internal/store"
	"elyon/internal/transfer"
	"elyon/internal/tray"
	"elyon/internal/ui"
)

const (
	instanceMutex = "Local\\Elyon-v2-instance"
	deviceUUIDKey = "device-uuid"
	logName       = "elyon.log"
	maxLogBytes   = 1 << 20 // au-dela, le journal est renomme en elyon.log.old
	eventQueue    = 16
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	user32           = syscall.NewLazyDLL("user32.dll")
	procCreateMutexW = kernel32.NewProc("CreateMutexW")
	procMessageBoxW  = user32.NewProc("MessageBoxW")
)

const (
	errorAlreadyExists = 183
	mbOK               = 0x0
	mbIconError        = 0x10
	mbIconInfo         = 0x40
)

func main() { os.Exit(run()) }

func run() int {
	tuneMemory(os.Getenv)
	logger, closeLog := openLog()
	defer closeLog()
	logf := logger.Printf

	release, already, err := singleInstance()
	if err != nil {
		logf("verrou d'instance unique : %v", err)
	} else if already {
		messageBox("Elyon est deja lance (icone dans la zone de notification).", mbIconInfo)
		return 0
	} else {
		defer release()
	}

	st, err := store.OpenDefault()
	if err != nil {
		logf("ouverture du coffre impossible : %v", err)
		messageBox("Elyon ne peut pas ouvrir son coffre de secrets : "+err.Error(), mbIconError)
		return 1
	}
	settings, err := st.LoadSettings()
	if err != nil {
		// Les parametres illisibles ne sont jamais remplaces en silence.
		logf("parametres illisibles, valeurs par defaut utilisees : %v", err)
		settings = config.Default()
	}
	deviceUUID, err := loadDeviceUUID(st)
	if err != nil {
		logf("identifiant du PC indisponible : %v", err)
		messageBox("Elyon ne peut pas creer l'identifiant de ce PC : "+err.Error(), mbIconError)
		return 1
	}

	hist := history.New(history.Config{TTL: settings.HistoryTTLDuration()})
	defer hist.Close()

	events := make(chan clipboard.Event, eventQueue)
	lis := clipboard.NewListener(func(ev clipboard.Event) {
		select {
		case events <- ev:
		default:
			logf("copie locale perdue : file pleine")
		}
	}, clipboard.NewAntiEcho(clipboard.DefaultEchoWindow, nil))

	started := time.Now()
	hub := ui.NewHub()
	var srv *net.Server
	var app *App
	// onCommand n'est appele qu'une fois l'icone affichee, donc apres le
	// demarrage du serveur.
	var onCommand func(tray.Command)
	tr := tray.New(tray.Config{
		OnCommand:  func(c tray.Command) { onCommand(c) },
		OnQRClosed: func() { app.CancelPairing() },
	})
	refresh := func() {
		connected := 0
		if srv != nil {
			connected = len(srv.Conns())
		}
		tr.SetState(tray.State{
			Connected: connected,
			Paired:    len(PairedPeers(st.List())),
			Paused:    app.Paused(),
			Pairing:   app.Pairing(),
		})
		hub.Changed()
	}
	ctx, stopTransfers := context.WithCancel(context.Background())
	defer stopTransfers()
	files := transfer.New(transfer.Config{
		Dir: func() (string, error) {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			return app.Settings().ReceiveDirOrDefault(home), nil
		},
		AutoAcceptMax: func() int64 { return app.Settings().Files.AutoAcceptMaxBytes },
		Ask: func(_, name string, size int64) bool {
			return tr.Confirm(fmt.Sprintf("Le telephone veut envoyer le fichier \"%s\" (%s).\n\nL'accepter ?",
				name, transfer.FormatSize(size)))
		},
		OnReceived: func(_, path string) {
			if app.Settings().System.DiscreetNotifications {
				tr.Notify("Elyon", "Fichier recu.")
			} else {
				tr.Notify("Fichier recu", filepath.Base(path))
			}
		},
		OnFailed: func(_, _ string, err error) {
			logf("reception de fichier interrompue : %v", withoutPath(err))
			tr.Notify("Elyon", "Reception de fichier interrompue.")
		},
		Logf: logf,
	})
	defer files.Close()
	app = NewApp(AppConfig{
		Settings:  settings,
		Clipboard: lis,
		History:   hist,
		Files:     files,
		Peers: func() []Peer {
			if srv == nil {
				return nil
			}
			conns := srv.Conns()
			out := make([]Peer, len(conns))
			for i, c := range conns {
				out[i] = c
			}
			return out
		},
		OnPairingClosed: func(s pairing.State) {
			tr.CloseQR()
			refresh()
			if s == pairing.StateUsed {
				tr.Notify("Elyon", "Telephone appaire.")
			} else if s == pairing.StateLocked {
				tr.Notify("Elyon", "Appairage bloque apres trop d'essais.")
			}
		},
		OnChange: hub.Changed,
		Logf:     logf,
	})

	srv, err = net.NewServer(net.ServerConfig{
		Addr:       fmt.Sprintf(":%d", settings.Network.Port),
		DeviceUUID: deviceUUID,
		Keys:       st,
		Pairing:    app.PairingSession,
		OnConnect: func(c *net.Conn, paired bool) {
			logf("telephone %s connecte (appairage : %v)", shortID(c.PeerUUID()), paired)
			refresh()
			if !paired && !app.Settings().System.DiscreetNotifications {
				tr.Notify("Elyon", "Telephone connecte.")
			}
		},
		OnMessage: func(c *net.Conn, m *protocol.Message) {
			app.OnMessage(c, m.Type, m.Payload)
		},
		OnDisconnect: func(c *net.Conn, err error) {
			logf("telephone %s deconnecte : %v", shortID(c.PeerUUID()), err)
			files.PeerGone(c.PeerUUID())
			refresh()
		},
		Logf: logf,
	})
	if err != nil {
		logf("serveur : %v", err)
		return 1
	}
	ln, err := stdnet.Listen("tcp", fmt.Sprintf(":%d", settings.Network.Port))
	if err != nil {
		logf("ecoute sur le port %d impossible : %v", settings.Network.Port, err)
		messageBox(fmt.Sprintf("Elyon ne peut pas ecouter sur le port %d : %v", settings.Network.Port, err), mbIconError)
		return 1
	}
	// Le port est lu sur l'ecouteur lui-meme : srv.Port() vaut 0 tant que la
	// goroutine ci-dessous n'a pas encore appele Serve.
	listenPort := ln.Addr().(*stdnet.TCPAddr).Port
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := srv.Serve(ln); err != nil && !errors.Is(err, net.ErrServerClosed) {
			logf("serveur arrete : %v", err)
		}
	}()
	defer func() {
		_ = srv.Close()
		wg.Wait()
	}()

	// L'annonce mDNS est utile mais pas indispensable (le telephone garde la
	// derniere adresse connue).
	if resp, err := net.NewResponder(net.ResponderConfig{
		DeviceUUID: deviceUUID, Port: listenPort, Addrs: net.PrivateIPv4s, Logf: logf,
	}); err != nil {
		logf("mDNS indisponible : %v", err)
	} else if err := resp.Start(); err != nil {
		logf("mDNS indisponible : %v", err)
	} else {
		defer resp.Close()
	}

	if err := lis.Start(); err != nil {
		logf("ecoute du presse-papiers impossible : %v", err)
		messageBox("Elyon ne peut pas surveiller le presse-papiers : "+err.Error(), mbIconError)
		return 1
	}
	defer lis.Stop()

	done := make(chan struct{})
	go func() {
		for {
			select {
			case ev := <-events:
				app.OnLocalCopy(ev)
			case <-done:
				return
			}
		}
	}()
	defer close(done)

	// Actions partagees par le menu de l'icone et la fenetre Elyon.
	var pairMu sync.Mutex
	startPairing := func() (*pairing.QR, error) {
		pairMu.Lock()
		defer pairMu.Unlock()
		ips := net.LocalIPv4s()
		if len(ips) == 0 {
			return nil, &ui.UserError{Msg: "Aucun réseau local : connectez le PC au Wi-Fi ou au câble."}
		}
		qr, err := app.StartPairing(ips[0].String(), listenPort, deviceUUID)
		if err != nil {
			logf("appairage impossible : %v", err)
			return nil, &ui.UserError{Msg: "Appairage impossible."}
		}
		refresh()
		return qr, nil
	}
	// sendFile ouvre le selecteur de fichier puis envoie le fichier choisi a
	// tous les telephones connectes. Le selecteur est ouvert en arriere-plan :
	// l'appelant n'attend pas le choix de l'utilisateur.
	sendFile := func() error {
		if len(srv.Conns()) == 0 {
			return &ui.UserError{Msg: "Aucun téléphone connecté."}
		}
		go func() {
			path, ok := tr.OpenFile("Elyon - envoyer un fichier au telephone")
			if !ok {
				return
			}
			conns := srv.Conns()
			if len(conns) == 0 {
				tr.Notify("Elyon", "Aucun telephone connecte.")
				return
			}
			for _, c := range conns {
				go func(c *net.Conn) {
					if err := files.SendFile(ctx, c, path); err != nil {
						err = withoutPath(err)
						logf("envoi de fichier vers %s impossible : %v", shortID(c.PeerUUID()), err)
						tr.Notify("Elyon", "Envoi impossible : "+err.Error())
						return
					}
					tr.Notify("Elyon", "Fichier envoye.")
				}(c)
			}
		}()
		return nil
	}
	// unpair oublie un telephone ("" : tous) et coupe sa connexion.
	unpair := func(id string) error {
		ids := PairedPeers(st.List())
		if id != "" {
			found := false
			for _, p := range ids {
				if p == id {
					found = true
				}
			}
			if !found {
				return ui.ErrNotFound
			}
			ids = []string{id}
		}
		var failed bool
		for _, p := range ids {
			if err := st.DeleteKey(p); err != nil {
				logf("suppression de la cle de %s impossible : %v", shortID(p), err)
				failed = true
			}
			srv.Disconnect(p)
		}
		refresh()
		if failed {
			return &ui.UserError{Msg: "Un téléphone n'a pas pu être oublié."}
		}
		return nil
	}

	// API locale de la fenetre Elyon (127.0.0.1, jeton aleatoire).
	uiSrv, err := ui.Listen(&uiBackend{d: uiDeps{
		App: app, History: hist, DeviceUUID: deviceUUID, Port: listenPort, Started: started,
		Paired: func() []string { return PairedPeers(st.List()) },
		Connected: func() map[string]string {
			out := map[string]string{}
			for _, c := range srv.Conns() {
				addr := ""
				if a := c.RemoteAddr(); a != nil {
					addr = a.String()
				}
				out[c.PeerUUID()] = addr
			}
			return out
		},
		Addresses: func() []string {
			var out []string
			for _, ip := range net.LocalIPv4s() {
				out = append(out, ip.String())
			}
			return out
		},
		Home:         os.UserHomeDir,
		SaveSettings: st.SaveSettings,
		StartPairing: func() error { _, err := startPairing(); return err },
		SendFile:     sendFile,
		Unpair:       unpair,
		Quit:         tr.Stop,
	}}, hub)
	var window *uiLauncher
	if err != nil {
		logf("API de la fenetre indisponible : %v", err)
	} else {
		go func() {
			if err := uiSrv.Serve(); err != nil {
				logf("API de la fenetre arretee : %v", err)
			}
		}()
		defer uiSrv.Close()
		window = &uiLauncher{addr: uiSrv.Addr(), token: uiSrv.Token()}
		defer window.Close()
	}
	openWindow := func() {
		if window == nil {
			tr.Notify("Elyon", "Fenêtre indisponible.")
			return
		}
		if err := window.Open(); err != nil {
			logf("ouverture de la fenetre impossible : %v", withoutPath(err))
			tr.Notify("Elyon", "Fenêtre Elyon introuvable : installez elyon_ui.exe à côté d'elyon.exe.")
		}
	}

	onCommand = func(cmd tray.Command) {
		switch cmd {
		case tray.CmdOpen:
			openWindow()
		case tray.CmdPair:
			qr, err := startPairing()
			if err != nil {
				tr.Notify("Elyon", err.Error())
				return
			}
			tr.ShowQR(qr, qr.Size, "Elyon - scannez avec le telephone")
		case tray.CmdSendFile:
			if err := sendFile(); err != nil {
				tr.Notify("Elyon", err.Error())
			}
		case tray.CmdPause:
			app.TogglePause()
			refresh()
		case tray.CmdClearHistory:
			hist.Clear()
			hub.Changed()
			tr.Notify("Elyon", "Historique vide.")
		case tray.CmdUnpairAll:
			if !tr.Confirm("Oublier tous les telephones appaires ? Il faudra les appairer a nouveau.") {
				return
			}
			_ = unpair("")
		case tray.CmdQuit:
			tr.Stop()
		}
	}

	logf("Elyon demarre (port %d)", listenPort)
	if err := tr.Run(func(err error) {
		if err == nil {
			go refresh()
			if !app.Settings().System.StartInTray {
				go openWindow()
			}
		}
	}); err != nil {
		logf("zone de notification indisponible : %v", err)
		return 1
	}
	app.CancelPairing()
	logf("Elyon arrete")
	return 0
}

// loadDeviceUUID lit l'UUID du PC dans le coffre ou en cree un.
func loadDeviceUUID(st *store.Store) (string, error) {
	b, err := st.Get(deviceUUIDKey)
	if err == nil {
		if id, err := net.NormalizeUUID(string(b)); err == nil {
			return id, nil
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	id, err := pairing.NewUUID()
	if err != nil {
		return "", err
	}
	return id, st.Put(deviceUUIDKey, []byte(id))
}

// singleInstance prend un mutex nomme ; already vaut true si Elyon tourne deja.
func singleInstance() (release func(), already bool, err error) {
	name, err := syscall.UTF16PtrFromString(instanceMutex)
	if err != nil {
		return nil, false, err
	}
	h, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return nil, false, callErr
	}
	if errno, ok := callErr.(syscall.Errno); ok && errno == errorAlreadyExists {
		syscall.CloseHandle(syscall.Handle(h))
		return nil, true, nil
	}
	return func() { syscall.CloseHandle(syscall.Handle(h)) }, false, nil
}

func messageBox(text string, icon uintptr) {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString("Elyon")
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbOK|icon)
}

// openLog ouvre %LOCALAPPDATA%\Elyon\elyon.log. Le journal ne contient ni
// contenu du presse-papiers, ni cle, ni UUID complet.
func openLog() (*log.Logger, func()) {
	dir, err := store.DefaultDir()
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err != nil {
		return log.New(io.Discard, "", 0), func() {}
	}
	path := filepath.Join(dir, logName)
	if fi, err := os.Stat(path); err == nil && fi.Size() > maxLogBytes {
		_ = os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return log.New(io.Discard, "", 0), func() {}
	}
	return log.New(&limitWriter{w: f, left: maxLogBytes}, "", log.LstdFlags), func() { f.Close() }
}
