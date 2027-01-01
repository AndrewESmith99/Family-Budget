package main

import (
	"strings"
	"testing"
)

func TestCheckConfig(t *testing.T) {
	for _, env := range []string{"TEST", "LIVE"} {
		t.Setenv("FAMILY_BUDGET_ENV", env)
		var out strings.Builder
		if err := run([]string{"check-config"}, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out.String(), "Family Budget "+env+"\n") {
			t.Errorf("expected %s identification, got %q", env, out.String())
		}
	}
}

func TestStartupRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		env  string
		args []string
	}{
		{"", []string{"check-config"}},
		{"unknown", []string{"check-config"}},
		{"TEST", nil},
		{"TEST", []string{"serve"}},
		{"TEST", []string{"check-config", "LIVE"}},
	} {
		t.Setenv("FAMILY_BUDGET_ENV", tc.env)
		var out strings.Builder
		if err := run(tc.args, &out); err == nil || out.Len() != 0 {
			t.Errorf("env %q, args %q: got %q, %v, want no output and error", tc.env, tc.args, out.String(), err)
		}
	}
}
