// Commande pairdemo : outil de mise au point qui ouvre une session d'appairage
// de 60 secondes, ecrit le QR code dans un fichier PNG (et, au choix, l'affiche
// dans le terminal), puis attend la fermeture de la session. Le module reseau
// n'existe pas encore : aucun telephone ne peut se connecter, l'outil sert a
// verifier le QR code et le comportement de la session.
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"time"

	"elyon/internal/pairing"
)

// localIP renvoie la premiere adresse IPv4 privee d'une interface active.
func localIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok {
				if ip4 := ipn.IP.To4(); ip4 != nil && ip4.IsPrivate() {
					return ip4.String()
				}
			}
		}
	}
	return ""
}

func main() {
	ip := flag.String("ip", "", "adresse IPv4 du PC (detectee par defaut)")
	port := flag.Int("port", 41234, "port TCP d'Elyon")
	pngPath := flag.String("png", "elyon-pairing.png", "fichier PNG du QR code (vide pour ne pas l'ecrire)")
	text := flag.Bool("text", false, "afficher aussi le QR code dans le terminal (fond sombre)")
	showURI := flag.Bool("show-uri", false, "afficher l'URI (elle contient la cle : test uniquement)")
	flag.Parse()

	if *ip == "" {
		*ip = localIP()
	}
	if *ip == "" {
		fmt.Fprintln(os.Stderr, "aucune adresse IPv4 privee trouvee : utilisez -ip")
		os.Exit(1)
	}
	deviceUUID, err := pairing.NewUUID()
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}

	closed := make(chan pairing.State, 1)
	sess, err := pairing.NewSession(pairing.Config{
		IP: *ip, Port: *port, DeviceUUID: deviceUUID,
		OnClose: func(st pairing.State) { closed <- st },
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}
	uri, err := sess.URI()
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}
	qr, err := pairing.EncodeQR([]byte(uri))
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}

	fmt.Printf("Session d'appairage ouverte pour %s:%d (QR code version %d, %dx%d modules)\n", *ip, *port, qr.Version, qr.Size, qr.Size)
	if *pngPath != "" {
		data, err := qr.PNG(8)
		if err == nil {
			err = os.WriteFile(*pngPath, data, 0o600)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "ecriture du PNG impossible :", err)
		} else {
			fmt.Println("QR code ecrit dans", *pngPath, "(a ouvrir avec une visionneuse d'images)")
		}
	}
	if *text {
		fmt.Print(qr.Text(true))
	}
	if *showURI {
		fmt.Println(uri)
	}
	fmt.Printf("Le QR code expire dans %d secondes. Ctrl+C pour annuler.\n", int(pairing.DefaultTTL/time.Second))

	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	select {
	case st := <-closed:
		fmt.Println("Session fermee :", stateName(st))
	case <-interrupt:
		sess.Cancel()
		fmt.Println("Session annulee.")
	}
}

func stateName(st pairing.State) string {
	switch st {
	case pairing.StateUsed:
		return "appairage reussi"
	case pairing.StateExpired:
		return "QR code expire"
	case pairing.StateCancelled:
		return "annulee"
	case pairing.StateLocked:
		return "verrouillee (trop d'essais)"
	}
	return "en attente"
}
