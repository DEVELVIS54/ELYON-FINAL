package main

import "runtime/debug"

// Budget memoire du cahier des charges (section 2) : 8 a 20 Mo de RAM avec
// l'historique actif. Le pire cas utile est d'environ 10 Mio : historique
// plein (5 Mio), une trame en clair (2 Mio) et un bloc de fichier (1 Mio),
// plus leurs copies de travail.
const (
	// memoryLimit est une limite souple : en l'approchant, le ramasse-miettes
	// travaille davantage et rend la memoire libre a Windows. Ce n'est pas un
	// plafond dur (Go le depasse plutot que de s'arreter).
	memoryLimit = 16 << 20
	// gcPercent rend le ramasse-miettes plus frequent que le reglage par
	// defaut (100) : les copies du presse-papiers sont de courte duree.
	gcPercent = 50
)

// tuneMemory applique le budget memoire. Les variables GOGC et GOMEMLIMIT,
// si elles sont definies, restent prioritaires (mesures et diagnostics).
func tuneMemory(getenv func(string) string) {
	if getenv("GOGC") == "" {
		debug.SetGCPercent(gcPercent)
	}
	if getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(memoryLimit)
	}
}
