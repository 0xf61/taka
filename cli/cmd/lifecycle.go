package cmd

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/0xf61/taka/cli/docker"
)

func runStart(ctx context.Context, explicitCtx string, args []string) error {
	if len(args) < 1 {
		return errors.New("usage: taka start <container>")
	}
	client, _, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	if err := client.StartContainer(ctx, args[0]); err != nil {
		return err
	}
	fmt.Println("started", args[0])
	return nil
}

func runStop(ctx context.Context, explicitCtx string, args []string) error {
	if len(args) < 1 {
		return errors.New("usage: taka stop <container>")
	}
	client, _, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	if err := client.StopContainer(ctx, args[0]); err != nil {
		return err
	}
	fmt.Println("stopped", args[0])
	return nil
}

func runRm(ctx context.Context, explicitCtx string, args []string) error {
	fs := flag.NewFlagSet("rm", flag.ContinueOnError)
	force := fs.Bool("f", false, "force remove running container")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("usage: taka rm [-f] <container>")
	}
	client, _, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	if err := client.RemoveContainer(ctx, fs.Arg(0), *force); err != nil {
		return err
	}
	fmt.Println("removed", fs.Arg(0))
	return nil
}

func runPull(ctx context.Context, explicitCtx string, args []string) error {
	target := "pwnbox"
	if len(args) > 0 {
		target = args[0]
	}
	_, dc, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	return docker.PullImage(ctx, dc, target)
}
