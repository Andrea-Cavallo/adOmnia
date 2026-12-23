// Command adomnia-remote-manifest writes the digest manifest of the bundled Remote SSH helpers.
package main

import (
	"fmt"
	"os"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: adomnia-remote-manifest <helpers dir> <version>")
		os.Exit(2)
	}
	if err := client.WriteManifest(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
