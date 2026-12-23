// Command adomnia-remote serves Code Studio over an SSH stdio channel.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// Version is injected by the release build.
var Version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print helper and protocol versions")
	flag.Parse()
	if *showVersion {
		fmt.Printf("adomnia-remote %s protocol %d\n", Version, protocol.Version)
		return
	}
	log.SetOutput(os.Stderr)
	if err := remotessh.Serve(os.Stdin, os.Stdout, Version); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
