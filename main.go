package main

import (
	"fmt"
	"os"

	"lazymcli/cmd"
)

var version = "dev" // Set by the release build with -ldflags.

func main() {
	if err := cmd.Run(os.Args[1:], version); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
