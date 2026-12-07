package main

import (
	"fmt"
	"os"

	"threadspire/internal/console"
)

func main() {
	if err := console.Run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "tsp:", err)
		os.Exit(1)
	}
}
