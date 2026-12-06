package cmd

import (
	"context"
	"flag"
	"os/exec"
	"runtime"

	"github.com/0xf61/taka/cli/auth"
	"github.com/0xf61/taka/cli/config"
	"github.com/0xf61/taka/cli/ui"
)

func runUI(ctx context.Context, explicitCtx string, args []string) error {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	bind := fs.String("bind", "", "listen address (default 127.0.0.1:7654)")
	noAuth := fs.Bool("no-auth", false, "disable auth (loopback bind only)")
	openBrowser := fs.Bool("open", false, "open browser after starting")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	addr := *bind
	if addr == "" {
		addr = cfg.Bind
	}

	generated := ""
	if !*noAuth && cfg.PasswordHash == "" && cfg.TokenHash == "" {
		generated, err = auth.RandomSecret(12)
		if err != nil {
			return err
		}
		cfg.PasswordHash, err = auth.HashPassword(generated)
		if err != nil {
			return err
		}
	}
	if err := config.EnsureCookieSecret(&cfg, false, auth.RandomSecret); err != nil {
		return err
	}
	if generated != "" {
		if err := config.Save(cfg); err != nil {
			return err
		}
	}

	srv, err := ui.NewServer(ui.ServerOptions{
		Bind:            addr,
		NoAuth:          *noAuth,
		DefaultContext:  explicitCtx,
		Config:          cfg,
		GeneratedSecret: generated,
	})
	if err != nil {
		return err
	}
	if *openBrowser {
		openURL("http://" + addr)
	}
	return srv.ListenAndServe(ctx)
}

func openURL(u string) {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", u).Start()
	case "linux":
		_ = exec.Command("xdg-open", u).Start()
	}
}
