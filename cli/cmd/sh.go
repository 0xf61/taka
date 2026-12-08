package cmd

import (
	"context"
	"errors"
	"flag"

	"github.com/0xf61/taka/cli/docker"
)

func runSh(ctx context.Context, explicitCtx string, args []string) error {
	shell := "/usr/bin/fish"
	noRecord := false
	raw := false
	fs := flag.NewFlagSet("sh", flag.ContinueOnError)
	fs.StringVar(&shell, "shell", shell, "shell path inside container (with --raw)")
	fs.BoolVar(&noRecord, "no-record", false, "disable asciinema recording")
	fs.BoolVar(&raw, "raw", false, "run shell directly without tmux or asciinema")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("usage: taka sh <container> [--no-record] [--raw] [--shell /usr/bin/fish]")
	}
	container := fs.Arg(0)
	_, dc, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	return docker.ExecInteractive(ctx, dc, container, docker.TerminalOpts{
		Record: !noRecord,
		Raw:    raw,
		Shell:  shell,
	})
}
