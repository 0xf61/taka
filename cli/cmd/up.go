package cmd

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/0xf61/taka/cli/config"
	"github.com/0xf61/taka/cli/docker"
)

type stringSlice []string

func (s *stringSlice) String() string { return strings.Join(*s, ",") }
func (s *stringSlice) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func runUp(ctx context.Context, explicitCtx string, args []string) error {
	fs := flag.NewFlagSet("up", flag.ContinueOnError)
	name := fs.String("name", "", "vessel name and hostname")
	netName := fs.String("net", "", "Docker network")
	workdir := fs.String("w", "", "host directory to mount at /workspace")
	port := fs.Int("p", 0, "host port mapped to container 1337 (Tuxee)")
	vpn := fs.Bool("vpn", true, "enable NET_ADMIN and /dev/net/tun")
	detach := fs.Bool("d", false, "run detached")
	rm := fs.Bool("rm", false, "remove container on exit")
	var wordlists stringSlice
	fs.Var(&wordlists, "wordlist", "host:container read-only wordlist mount (repeatable)")

	if err := fs.Parse(args); err != nil {
		return err
	}
	target := "pwnbox"
	if fs.NArg() > 0 {
		target = fs.Arg(0)
	}
	if fs.NArg() > 1 && *name == "" {
		*name = fs.Arg(1)
	}

	cfg, _ := config.Load()
	wlMap := make(map[string]string, len(cfg.Wordlists)+len(wordlists))
	for k, v := range cfg.Wordlists {
		wlMap[k] = v
	}
	for _, item := range wordlists {
		hostP, contP, ok := strings.Cut(item, ":")
		if !ok {
			return fmt.Errorf("invalid --wordlist %q (expected host:container)", item)
		}
		wlMap[hostP] = contP
	}

	if *workdir == "." {
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		*workdir = wd
	}
	if *detach && *port == 0 && target == "pwnbox" {
		*port = docker.FindFreePort(1337)
	}

	_, dc, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	spec := docker.RunSpec{
		Preset:    target,
		Name:      *name,
		Network:   *netName,
		Workdir:   *workdir,
		Wordlists: wlMap,
		Port:      *port,
		VPN:       *vpn,
		Detach:    *detach,
		Remove:    *rm,
	}
	id, err := docker.RunContainer(ctx, dc, spec)
	if err != nil {
		return err
	}
	if *detach {
		fmt.Println(id)
		if *port > 0 {
			fmt.Printf("Tuxee: http://127.0.0.1:%d\n", *port)
		}
	}
	return nil
}
