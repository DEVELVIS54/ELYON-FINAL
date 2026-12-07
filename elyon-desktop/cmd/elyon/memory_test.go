package main

import (
	"runtime/debug"
	"testing"
)

func TestTuneMemory(t *testing.T) {
	oldGC := debug.SetGCPercent(100)
	oldLimit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() {
		debug.SetGCPercent(oldGC)
		debug.SetMemoryLimit(oldLimit)
	})

	tuneMemory(func(string) string { return "" })
	if got := debug.SetMemoryLimit(-1); got != memoryLimit {
		t.Fatalf("limite %d, %d attendue", got, memoryLimit)
	}
	if got := debug.SetGCPercent(gcPercent); got != gcPercent {
		t.Fatalf("GOGC %d, %d attendu", got, gcPercent)
	}

	// Les variables d'environnement restent prioritaires.
	debug.SetGCPercent(100)
	debug.SetMemoryLimit(1 << 40)
	tuneMemory(func(k string) string { return "1" })
	if debug.SetGCPercent(100) != 100 || debug.SetMemoryLimit(-1) != 1<<40 {
		t.Fatal("GOGC et GOMEMLIMIT doivent etre respectes")
	}
}
