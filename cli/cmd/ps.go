package cmd

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
)

func runPS(ctx context.Context, explicitCtx string, args []string) error {
	fs := flag.NewFlagSet("ps", flag.ContinueOnError)
	all := fs.Bool("a", false, "include stopped containers")
	allLong := fs.Bool("all", false, "include stopped containers")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	client, _, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	list, err := client.ListContainers(ctx, *all || *allLong)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(list)
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tIMAGE\tSTATE\tNETWORKS\tTUXEE")
	for _, c := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			c.Name, c.Image, c.State, strings.Join(c.Networks, ","), c.TuxeeURL)
	}
	return tw.Flush()
}
