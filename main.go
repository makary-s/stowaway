package main

import (
	_ "embed"
	"os"

	"stowaway/internal/commands"
)

//go:embed shell/stowaway.bash
var hook string

// Release builds set this to the Git tag with -ldflags.
var version = "dev"

func main() { os.Exit(commands.Run(hook, version)) }
