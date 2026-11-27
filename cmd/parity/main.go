package main

import (
	"os"

	"github.com/mate1983/paritygate/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
