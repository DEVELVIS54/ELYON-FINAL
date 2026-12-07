//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "Elyon pour PC ne fonctionne que sous Windows.")
	os.Exit(1)
}
