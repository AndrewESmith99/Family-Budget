// Package config selects one deployment profile before any storage or network use.
package config

import "errors"

type Config struct {
	Environment string
	ListenAddr  string
	DataDir     string
}

// ForEnvironment keeps the listener and storage location tied to the same
// environment. An omitted or misspelt setting must never select a profile.
func ForEnvironment(name string) (Config, error) {
	switch name {
	case "TEST":
		return Config{
			Environment: name,
			ListenAddr:  "127.0.0.1:8081",
			DataDir:     "/var/lib/family-budget-test",
		}, nil
	case "LIVE":
		return Config{
			Environment: name,
			ListenAddr:  "127.0.0.1:8082",
			DataDir:     "/var/lib/family-budget-live",
		}, nil
	default:
		return Config{}, errors.New("FAMILY_BUDGET_ENV must be set to TEST or LIVE")
	}
}
