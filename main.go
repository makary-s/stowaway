package main

import (
	_ "embed"
	"os"

	"stowaway/internal/commands"
)

//go:embed shell/stowaway.bash
var hook string

func main() { os.Exit(commands.Run(hook)) }
