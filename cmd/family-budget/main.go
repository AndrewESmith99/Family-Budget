package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/AndrewESmith99/Family-Budget/internal/config"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) != 1 || args[0] != "check-config" {
		return errors.New("usage: family-budget check-config")
	}

	cfg, err := config.ForEnvironment(os.Getenv("FAMILY_BUDGET_ENV"))
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(out, "Family Budget %s\nListener %s\nData directory %s\n",
		cfg.Environment, cfg.ListenAddr, cfg.DataDir)
	return err
}
