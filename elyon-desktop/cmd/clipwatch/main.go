//go:build windows

// Commande clipwatch : outil de mise au point qui affiche les changements du
// presse-papiers vus par Elyon (apres filtrage des contenus sensibles et
// assainissement du HTML). Sans l'option -show, le contenu n'est jamais affiche.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"elyon/internal/clipboard"
)

func main() {
	show := flag.Bool("show", false, "afficher le contenu (outil de test uniquement)")
	flag.Parse()

	l := clipboard.NewListener(func(e clipboard.Event) {
		fmt.Printf("[%s] #%d texte=%d octets, html=%d octets\n",
			time.Now().Format("15:04:05.000"), e.Seq, len(e.Text), len(e.HTML))
		if *show {
			fmt.Printf("  texte : %q\n  html  : %q\n", e.Text, e.HTML)
		}
	}, nil)
	if err := l.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}
	defer l.Stop()

	fmt.Println("Ecoute du presse-papiers... (Ctrl+C pour arreter)")
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
}
