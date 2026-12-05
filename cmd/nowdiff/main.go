package main

import (
	"os"

	"github.com/yakupseymen/nowdiff/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
