package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/0xf61/taka/cli/auth"
	"github.com/0xf61/taka/cli/config"
)

func runAuth(_ context.Context, _ string, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: taka auth <set|token|status>")
	}
	switch args[0] {
	case "set":
		return runAuthSet()
	case "token":
		return runAuthToken()
	case "status":
		return runAuthStatus()
	default:
		return fmt.Errorf("unknown auth subcommand %q", args[0])
	}
}

func runAuthSet() error {
	pw, err := auth.ReadSecretPrompt("New taka password: ")
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.PasswordHash = hash
	if err := config.EnsureCookieSecret(&cfg, true, auth.RandomSecret); err != nil {
		return err
	}
	if err := config.Save(cfg); err != nil {
		return err
	}
	fmt.Println("password updated (previous sessions invalidated)")
	return nil
}

func runAuthToken() error {
	tok, err := auth.RandomSecret(24)
	if err != nil {
		return err
	}
	hash, err := auth.HashToken(tok)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.TokenHash = hash
	if err := config.EnsureCookieSecret(&cfg, true, auth.RandomSecret); err != nil {
		return err
	}
	if err := config.Save(cfg); err != nil {
		return err
	}
	fmt.Println("API token (shown once):", tok)
	return nil
}

func runAuthStatus() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	p, _ := config.Path()
	fmt.Printf("config: %s\npassword set: %v\ntoken set: %v\n",
		p, cfg.PasswordHash != "", cfg.TokenHash != "")
	return nil
}
