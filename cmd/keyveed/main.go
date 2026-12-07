// Command keyveed runs a keyvee server node.
package main

import (
	"fmt"
	"os"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "keyveed:", err)
		os.Exit(1)
	}
}

func run() error {
	// TODO(egg): parse flags into a server config, then build and run internal/server.
	fmt.Println("keyveed: not implemented yet")
	return nil
}
