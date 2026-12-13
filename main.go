package main

import (
	"os"

	"github.com/adegoodyer/renovate/cmd"
)

// Set by GoReleaser ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	os.Exit(cmd.Execute(version, commit, date))
}
