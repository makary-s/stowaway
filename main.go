package main

import (
	_ "embed"
	"os"
	"stowaway/internal/app"
)

//go:embed shell/stowaway.bash
var hook string

func main() { os.Exit(app.Run(hook)) }
