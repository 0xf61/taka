package cmd

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
)

func runNet(ctx context.Context, explicitCtx string, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: taka net <ls|create|connect|disconnect|rm>")
	}
	client, _, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	switch args[0] {
	case "ls":
		nets, err := client.ListNetworks(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "NAME\tDRIVER\tSUBNET\tINTERNAL\tVESSELS")
		for _, n := range nets {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%v\t%d\n", n.Name, n.Driver, n.Subnet, n.Internal, len(n.Containers))
		}
		return tw.Flush()
	case "create":
		fs := flag.NewFlagSet("net create", flag.ContinueOnError)
		driver := fs.String("driver", "bridge", "network driver")
		subnet := fs.String("subnet", "", "CIDR subnet")
		internal := fs.Bool("internal", false, "internal-only network")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("usage: taka net create [--driver bridge] [--subnet CIDR] [--internal] <name>")
		}
		n, err := client.CreateNetwork(ctx, fs.Arg(0), *driver, *subnet, *internal)
		if err != nil {
			return err
		}
		fmt.Println(n.ID, n.Name)
		return nil
	case "connect":
		if len(args) < 3 {
			return errors.New("usage: taka net connect <network> <container>")
		}
		return client.ConnectNetwork(ctx, args[1], args[2])
	case "disconnect":
		if len(args) < 3 {
			return errors.New("usage: taka net disconnect <network> <container>")
		}
		return client.DisconnectNetwork(ctx, args[1], args[2])
	case "rm":
		if len(args) < 2 {
			return errors.New("usage: taka net rm <network>")
		}
		return client.RemoveNetwork(ctx, args[1])
	default:
		return fmt.Errorf("unknown net subcommand %q", args[0])
	}
}
