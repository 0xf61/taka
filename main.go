package main

import (
	"os"

	"github.com/0xf61/taka/cli/cmd"
)

func main() {
	os.Exit(cmd.Run(os.Args[1:]))
}
