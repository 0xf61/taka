package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/0xf61/taka/cli/docker"
	"github.com/0xf61/taka/cli/version"
)

type handler func(ctx context.Context, explicitCtx string, args []string) error

var commands = map[string]handler{
	"ps":      runPS,
	"ls":      runPS,
	"up":      runUp,
	"sh":      runSh,
	"start":   runStart,
	"stop":    runStop,
	"rm":      runRm,
	"export":  runExport,
	"import":  runImport,
	"pull":    runPull,
	"net":     runNet,
	"ctx":     runCtx,
	"auth":    runAuth,
	"update":  runUpdate,
	"ui":      runUI,
	"serve":   runUI,
	"version": runVersion,
}

// Run parses global flags, dispatches the subcommand, and returns an exit code.
func Run(args []string) int {
	explicitCtx, rest, showVer, showHelp, err := parseGlobal(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "taka: %v\n", err)
		return 2
	}
	if showVer {
		fmt.Println(version.String())
		return 0
	}
	if showHelp || len(rest) == 0 {
		printUsage()
		return 0
	}
	fn, ok := commands[rest[0]]
	if !ok {
		fmt.Fprintf(os.Stderr, "taka: unknown command %q\n", rest[0])
		printUsage()
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := fn(ctx, explicitCtx, rest[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "taka %s: %v\n", rest[0], err)
		return 1
	}
	return 0
}

func parseGlobal(args []string) (explicitCtx string, rest []string, showVer, showHelp bool, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-v" || a == "--version":
			showVer = true
		case a == "-h" || a == "--help":
			if len(rest) == 0 {
				showHelp = true
				continue
			}
			rest = append(rest, a)
		case a == "--context":
			if i+1 >= len(args) {
				return "", nil, false, false, fmt.Errorf("--context requires a value")
			}
			explicitCtx = args[i+1]
			i++
		case len(a) > 10 && a[:10] == "--context=":
			explicitCtx = a[10:]
		default:
			rest = append(rest, args[i:]...)
			return explicitCtx, rest, showVer, showHelp, nil
		}
	}
	return explicitCtx, rest, showVer, showHelp, nil
}

func resolveClient(explicitCtx string) (docker.Client, docker.Context, error) {
	if explicitCtx != "" && explicitCtx != "env" {
		if err := docker.ValidateContextName(explicitCtx); err != nil {
			return nil, docker.Context{}, err
		}
	}
	_, active, err := docker.DiscoverContexts(explicitCtx)
	if err != nil {
		return nil, docker.Context{}, err
	}
	return docker.NewClient(active), active, nil
}

func runVersion(_ context.Context, _ string, _ []string) error {
	fmt.Println(version.String())
	return nil
}

func printUsage() {
	fmt.Print(`taka — maritime container deck & CLI (` + version.Version + `)

Usage:
  taka [--context NAME] <command> [flags]

Commands:
  up [preset|image]   Launch a vessel (pwnbox, kali, arch, alpine)
  sh <container>      Attach interactive shell inside container
  ps, ls              List containers
  start|stop|rm       Manage container lifecycle
  export <container>  Export container diff (.tar.gz)
  import <ctr> <file> Import .tar.gz archive into container
  pull [preset|image] Pull image
  net <subcommand>    Live network control (ls, create, connect, disconnect, rm)
  ctx [name]          List or switch Docker context
  ui, serve           Start embedded WebUI server
  auth <subcommand>   Manage WebUI credentials (set, token, status)
  update [--check]    Self-update taka from GitHub Releases
  version             Print DateVer version
`)
}
