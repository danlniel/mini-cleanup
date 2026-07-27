package main

import (
	"flag"
	"fmt"
	"os"
)

// version is stamped at release time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("mini-cleanup", version)
		os.Exit(0)
	}
	fmt.Println("mini-cleanup: TUI coming in Task 7")
}
