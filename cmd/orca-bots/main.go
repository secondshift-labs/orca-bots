// Command orca-bots sets up and keeps the Orca bots of secondshift-labs.
package main

import (
	"os"
	// A precheck reads the times of Orca's runs. With the zone data in the binary, a time is the same instant
	// on a machine that has no zone files.
	_ "time/tzdata"

	"github.com/secondshift-labs/orca-bots/internal/cli"
)

func main() {
	os.Exit(cli.Execute(cli.Process(), os.Args[1:]))
}
