package cmd

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/0xf61/taka/cli/docker"
)

func runExport(ctx context.Context, explicitCtx string, args []string) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	outPath := fs.String("o", "", "output .tar.gz file (default: <name>-<date>.tar.gz)")
	targetPath := fs.String("path", "", "specific container path to export instead of overlayfs diff")
	allDiff := fs.Bool("all", false, "include all changed container paths (not only /root, /home, /workspace)")
	includeCache := fs.Bool("include-cache", false, "include ~/.cache directories in diff exports")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("usage: taka export <container> [-o file.tar.gz] [--path /root/.nxc] [--all] [--include-cache]")
	}
	id := fs.Arg(0)
	client, dc, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	dest := *outPath
	if dest == "" {
		dest = docker.ExportFilename(ctx, client, id, time.Now())
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()

	opts := docker.ExportOptions{
		TargetPath:   *targetPath,
		AllDiff:      *allDiff,
		IncludeCache: *includeCache,
	}
	if err := docker.ExportContainerArchive(ctx, dc, id, opts, f); err != nil {
		_ = os.Remove(dest)
		return err
	}
	fmt.Println(dest)
	return nil
}

func runImport(ctx context.Context, explicitCtx string, args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	destPath := fs.String("dest", "/", "destination path inside container")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return errors.New("usage: taka import <container> <archive.tar.gz> [--dest /]")
	}
	id := fs.Arg(0)
	archive := fs.Arg(1)
	_, dc, err := resolveClient(explicitCtx)
	if err != nil {
		return err
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := docker.ImportContainerArchive(ctx, dc, id, *destPath, f); err != nil {
		return err
	}
	fmt.Printf("imported %s -> %s:%s\n", archive, id, *destPath)
	return nil
}
