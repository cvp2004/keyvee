// Command keyvee is the command-line client for a keyvee cluster.
package main

import (
	"fmt"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "keyvee:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fmt.Println("keyvee: not implemented yet")
	return nil
}
