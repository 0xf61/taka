package cmd

import (
	"context"
	"flag"
	"fmt"

	"github.com/0xf61/taka/cli/update"
	"github.com/0xf61/taka/cli/version"
)

func runUpdate(ctx context.Context, _ string, args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "only check for newer release")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *checkOnly {
		tag, newer, err := update.Check(ctx)
		if err != nil {
			return err
		}
		if newer {
			fmt.Printf("update available: %s -> %s\n", version.Version, tag)
		} else {
			fmt.Printf("up to date (%s)\n", version.Version)
		}
		return nil
	}
	tag, err := update.Apply(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("taka is at %s\n", tag)
	return nil
}
