package cmd

import (
	"context"
	"errors"
	"flag"
	"strings"

	"github.com/0xf61/taka/cli/docker"
)

func runSh(ctx context.Context, explicitCtx string, args []string) error {
	shell := "/usr/bin/fish"
	var container string
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--shell" || strings.HasPrefix(args[i], "--shell=") {
			flagArgs = append(flagArgs, args[i])
			if args[i] == "--shell" && i+1 < len(args) {
				flagArgs = append(flagArgs, args[i+1])
				i++
			}
			continue
		}
		if container == "" && !strings.HasPrefix(args[i], "-") {
			container = args[i]
			continue
		}
		flagArgs = append(flagArgs, args[i])
	}
	fs := flag.NewFlagSet("sh", flag.ContinueOnError)
	fs.StringVar(&shell, "shell", shell, "shell path inside container")
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if container == "" {
		return errors.New("usage: taka sh <container> [--shell /usr/bin/fish]")
	}
	_, dc, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	return docker.ExecInteractive(ctx, dc, container, shell)
}
