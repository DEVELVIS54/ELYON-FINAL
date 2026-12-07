package tray

import (
	"strings"
	"testing"
)

func TestStatusAndTooltip(t *testing.T) {
	cases := []struct {
		s    State
		want string
	}{
		{State{}, "Elyon - Aucun telephone appaire"},
		{State{Paired: 1}, "Elyon - Aucun telephone connecte"},
		{State{Paired: 1, Connected: 1}, "Elyon - 1 telephone connecte"},
		{State{Paired: 3, Connected: 2, Paused: true}, "Elyon - 2 telephones connectes (en pause)"},
	}
	for _, c := range cases {
		if got := Tooltip(c.s); got != c.want {
			t.Errorf("%+v : %q, attendu %q", c.s, got, c.want)
		}
	}
}

func find(items []Item, c Command) Item {
	for _, it := range items {
		if it.Cmd == c && !it.Separator {
			return it
		}
	}
	return Item{}
}

func TestMenu(t *testing.T) {
	m := Menu(State{})
	if !m[0].Disabled || m[0].Cmd != CmdNone || m[0].Label != "Aucun telephone appaire" {
		t.Fatal("la premiere ligne doit etre l'etat, non cliquable")
	}
	if !find(m, CmdUnpairAll).Disabled || find(m, CmdPair).Disabled || find(m, CmdPause).Checked || !find(m, CmdSendFile).Disabled {
		t.Fatal("etat initial du menu incorrect")
	}
	if m[2].Cmd != CmdOpen || m[2].Disabled {
		t.Fatal("Ouvrir Elyon doit suivre la ligne d'etat et etre actif")
	}
	if m[len(m)-1].Cmd != CmdQuit {
		t.Fatal("Quitter doit etre la derniere entree")
	}
	m = Menu(State{Paired: 1, Paused: true, Pairing: true})
	if find(m, CmdUnpairAll).Disabled || !find(m, CmdPair).Disabled || !find(m, CmdPause).Checked {
		t.Fatal("menu pendant un appairage et en pause incorrect")
	}
	if find(Menu(State{Paired: 1, Connected: 1}), CmdSendFile).Disabled {
		t.Fatal("l'envoi de fichier doit etre possible avec un telephone connecte")
	}
	for _, it := range m {
		if strings.ContainsAny(it.Label, "&\t") {
			t.Fatalf("caractere reserve dans %q", it.Label)
		}
	}
}

func TestTooltipLength(t *testing.T) {
	if len(Tooltip(State{Paired: 1, Connected: 1 << 30, Paused: true})) > 127 {
		t.Fatal("info-bulle trop longue")
	}
}
