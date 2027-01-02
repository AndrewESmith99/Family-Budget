package envlock

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSharedServeLocksBlockExclusiveMaintenance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "environment.lock")
	first, err := Acquire(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Acquire(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if _, err := Acquire(path, true); !errors.Is(err, ErrBusy) {
		t.Fatalf("maintenance lock returned %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	maintenance, err := Acquire(path, true)
	if err != nil {
		t.Fatal(err)
	}
	maintenance.Close()
}
