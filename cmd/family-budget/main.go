package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/AndrewESmith99/Family-Budget/internal/auth"
	"github.com/AndrewESmith99/Family-Budget/internal/config"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
	"github.com/AndrewESmith99/Family-Budget/internal/envlock"
	"github.com/AndrewESmith99/Family-Budget/internal/httpserver"
	"golang.org/x/term"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] == "create-admin" && len(args) != 2) ||
		((args[0] == "test-reset" || args[0] == "test-sample") && (len(args) != 3 || args[1] != "--confirm" || args[2] != "TEST")) ||
		(args[0] == "migrate-live" && (len(args) != 3 || args[1] != "--confirm" || args[2] != "LIVE")) ||
		(args[0] != "create-admin" && args[0] != "test-reset" && args[0] != "test-sample" && args[0] != "migrate-live" && len(args) != 1) {
		return errors.New("usage: family-budget check-config | migrate | migrate-live --confirm LIVE | create-admin USERNAME | serve | test-sample --confirm TEST | test-reset --confirm TEST")
	}

	cfg, err := config.ForEnvironment(os.Getenv("FAMILY_BUDGET_ENV"))
	if err != nil {
		return err
	}

	ctx := context.Background()
	switch args[0] {
	case "check-config":
		_, err = fmt.Fprintf(out, "Family Budget %s\nListener %s\nData directory %s\n",
			cfg.Environment, cfg.ListenAddr, cfg.DataDir)
		return err
	case "migrate":
		return migrate(ctx, cfg, out)
	case "migrate-live":
		return migrateLive(ctx, cfg, out)
	case "test-reset":
		return resetTest(ctx, cfg, out)
	case "test-sample":
		return loadTestSample(ctx, cfg, out)
	case "create-admin", "serve":
		return accountCommand(ctx, cfg, args, out)
	default:
		return errors.New("unknown command")
	}
}

func databasePath(cfg config.Config) (string, error) {
	dir, err := filepath.EvalSymlinks(cfg.DataDir)
	if err != nil {
		return "", err
	}
	if dir != cfg.DataDir || !filepath.IsAbs(dir) {
		return "", errors.New("data directory must be an absolute path without symbolic links")
	}
	return filepath.Join(dir, "family-budget.sqlite3"), nil
}

func migrate(ctx context.Context, cfg config.Config, out io.Writer) error {
	if cfg.Environment != "TEST" {
		return errors.New("migration is currently available only in TEST")
	}
	return migrateEnvironment(ctx, cfg, out)
}

// migrateLive is a separate command with an explicit LIVE confirmation. It
// applies the versioned schema only; it never starts or deploys the service.
func migrateLive(ctx context.Context, cfg config.Config, out io.Writer) error {
	if cfg.Environment != "LIVE" {
		return errors.New("LIVE migration requires FAMILY_BUDGET_ENV=LIVE")
	}
	return migrateEnvironment(ctx, cfg, out)
}

func migrateEnvironment(ctx context.Context, cfg config.Config, out io.Writer) error {
	path, err := databasePath(cfg)
	if err != nil {
		return err
	}
	lock, err := envlock.Acquire(filepath.Join(cfg.DataDir, "family-budget.lock"), true)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := database.Migrate(ctx, path); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Family Budget %s database is up to date\n", cfg.Environment)
	return err
}

func accountCommand(ctx context.Context, cfg config.Config, args []string, out io.Writer) error {
	path, err := databasePath(cfg)
	if err != nil {
		return err
	}
	exclusive := args[0] != "serve"
	lock, err := envlock.Acquire(filepath.Join(cfg.DataDir, "family-budget.lock"), exclusive)
	if err != nil {
		return err
	}
	defer lock.Close()
	db, err := database.Open(ctx, path)
	if err != nil {
		return err
	}
	defer db.Close()
	if args[0] == "create-admin" {
		password, err := readPassword(out, int(os.Stdin.Fd()))
		if err != nil {
			return err
		}
		if err := auth.CreateAdmin(ctx, db, args[1], password); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Family Budget %s administrator created\n", cfg.Environment)
		return err
	}

	handler, err := httpserver.NewWithDataDir(db, cfg.Environment, os.Getenv("FAMILY_BUDGET_ORIGIN"),
		os.Getenv("FAMILY_BUDGET_SESSION_KEY"), cfg.DataDir)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr: cfg.ListenAddr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute,
	}
	return srv.ListenAndServe()
}

func readPassword(out io.Writer, fd int) (string, error) {
	if !term.IsTerminal(fd) {
		return "", errors.New("administrator setup requires an interactive terminal")
	}
	fmt.Fprint(out, "New password (15 to 256 characters): ")
	first, err := term.ReadPassword(fd)
	fmt.Fprintln(out)
	if err != nil {
		return "", err
	}
	defer clear(first)
	fmt.Fprint(out, "Confirm password: ")
	second, err := term.ReadPassword(fd)
	fmt.Fprintln(out)
	if err != nil {
		return "", err
	}
	defer clear(second)
	if !bytes.Equal(first, second) {
		return "", errors.New("passwords do not match")
	}
	return string(first), nil
}
