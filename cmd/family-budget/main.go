package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/AndrewESmith99/Family-Budget/internal/config"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) != 1 || (args[0] != "check-config" && args[0] != "migrate") {
		return errors.New("usage: family-budget check-config | migrate")
	}

	cfg, err := config.ForEnvironment(os.Getenv("FAMILY_BUDGET_ENV"))
	if err != nil {
		return err
	}

	if args[0] == "migrate" {
		return migrate(context.Background(), cfg, out)
	}
	_, err = fmt.Fprintf(out, "Family Budget %s\nListener %s\nData directory %s\n",
		cfg.Environment, cfg.ListenAddr, cfg.DataDir)
	return err
}

func migrate(ctx context.Context, cfg config.Config, out io.Writer) error {
	if cfg.Environment != "TEST" {
		return errors.New("migration is currently available only in TEST")
	}
	dir, err := filepath.EvalSymlinks(cfg.DataDir)
	if err != nil {
		return err
	}
	if dir != cfg.DataDir || !filepath.IsAbs(dir) {
		return errors.New("TEST data directory must be an absolute path without symbolic links")
	}
	path := filepath.Join(cfg.DataDir, "family-budget.sqlite3")
	if err := database.Migrate(ctx, path); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Family Budget TEST database is up to date")
	return err
}
