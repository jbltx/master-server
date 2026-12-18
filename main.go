// Command master-server runs a master server for Valve's legacy Master
// Server Query Protocol, and a client to query one.
package main

import (
	"fmt"
	"os"

	"github.com/jbltx/master-server/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
