package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/AndrewESmith99/Family-Budget/internal/auth"
	"github.com/AndrewESmith99/Family-Budget/internal/config"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
	"github.com/AndrewESmith99/Family-Budget/internal/envlock"
	"github.com/AndrewESmith99/Family-Budget/internal/samples"
)

func loadTestSample(ctx context.Context, cfg config.Config, out io.Writer) error {
	if err := testEnvironment(cfg); err != nil {
		return err
	}
	path, err := databasePath(cfg)
	if err != nil {
		return err
	}
	lock, err := envlock.Acquire(filepath.Join(cfg.DataDir, "family-budget.lock"), true)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := recordTestOperation(cfg.DataDir, "sample", "started"); err != nil {
		return err
	}
	db, err := database.Open(ctx, path)
	if err == nil {
		err = samples.Load(ctx, db)
		closeErr := db.Close()
		if err == nil {
			err = closeErr
		}
	}
	if err != nil {
		_ = recordTestOperation(cfg.DataDir, "sample", "failed")
		return err
	}
	if err := recordTestOperation(cfg.DataDir, "sample", "completed"); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Synthetic TEST sample loaded for 2027")
	return err
}

func resetTest(ctx context.Context, cfg config.Config, out io.Writer) error {
	if err := testEnvironment(cfg); err != nil {
		return err
	}
	path, err := databasePath(cfg)
	if err != nil {
		return err
	}
	lock, err := envlock.Acquire(filepath.Join(cfg.DataDir, "family-budget.lock"), true)
	if err != nil {
		_ = recordTestOperation(cfg.DataDir, "reset", "refused-active-service")
		return err
	}
	defer lock.Close()
	if err := recordTestOperation(cfg.DataDir, "reset", "started"); err != nil {
		return err
	}
	failed := func(err error) error {
		if logErr := recordTestOperation(cfg.DataDir, "reset", "failed"); logErr != nil {
			return errors.Join(err, logErr)
		}
		return err
	}
	db, err := database.Open(ctx, path)
	if err != nil {
		return failed(fmt.Errorf("refusing to reset an invalid TEST database: %w", err))
	}
	if err := db.Close(); err != nil {
		return failed(err)
	}
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if _, err := os.Lstat(path + suffix); err == nil {
			return failed(errors.New("refusing to reset while SQLite sidecar files remain"))
		} else if !errors.Is(err, os.ErrNotExist) {
			return failed(err)
		}
	}
	sources := filepath.Join(cfg.DataDir, "migration-sources")
	if info, err := os.Lstat(sources); err == nil && !info.IsDir() {
		return failed(errors.New("refusing to remove unexpected migration source path"))
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return failed(err)
	}
	replacement := filepath.Join(cfg.DataDir, ".family-budget-reset-"+auth.RandomToken()+".sqlite3")
	defer os.Remove(replacement)
	if err := database.Migrate(ctx, replacement); err != nil {
		return failed(fmt.Errorf("prepare clean TEST database: %w", err))
	}
	check, err := database.Open(ctx, replacement)
	if err != nil {
		return failed(fmt.Errorf("validate clean TEST database: %w", err))
	}
	if err := check.Close(); err != nil {
		return failed(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		return failed(fmt.Errorf("replace TEST database: %w", err))
	}
	if err := syncDirectory(cfg.DataDir); err != nil {
		return failed(err)
	}
	if err := os.RemoveAll(sources); err != nil {
		return failed(fmt.Errorf("remove TEST migration sources: %w", err))
	}
	if err := recordTestOperation(cfg.DataDir, "reset", "completed"); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "TEST database reset to the clean Stage 1 schema; create the administrator again")
	return err
}

func testEnvironment(cfg config.Config) error {
	if cfg.Environment != "TEST" {
		return errors.New("this operation is restricted to the TEST environment")
	}
	live, err := config.ForEnvironment("LIVE")
	if err != nil || cfg.DataDir == live.DataDir {
		return errors.New("TEST and LIVE storage locations must remain separate")
	}
	return nil
}

func recordTestOperation(dataDir, action, outcome string) error {
	path := filepath.Join(dataDir, "test-operations.log")
	if info, err := os.Lstat(path); err == nil && (!info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0) {
		return errors.New("TEST operations log must be a private regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeErr := fmt.Fprintf(file, "%s TEST %s %s\n", time.Now().UTC().Format(time.RFC3339), action, outcome)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
