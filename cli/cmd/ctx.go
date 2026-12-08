package cmd

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/0xf61/taka/cli/docker"
)

func runCtx(ctx context.Context, explicitCtx string, args []string) error {
	if len(args) > 0 {
		if err := docker.UseContext(ctx, args[0]); err != nil {
			return err
		}
		fmt.Println("switched context to", args[0])
		return nil
	}
	list, _, err := docker.DiscoverContexts(explicitCtx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ACTIVE\tNAME\tTRANSPORT\tENDPOINT")
	for _, c := range list {
		mark := ""
		if c.Active {
			mark = "*"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", mark, c.Name, c.Transport, c.Host)
	}
	return tw.Flush()
}
