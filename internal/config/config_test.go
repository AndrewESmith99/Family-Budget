package config

import "testing"

func TestDeploymentProfiles(t *testing.T) {
	for _, want := range []Config{
		{Environment: "TEST", ListenAddr: "127.0.0.1:8081", DataDir: "/var/lib/family-budget-test"},
		{Environment: "LIVE", ListenAddr: "127.0.0.1:8082", DataDir: "/var/lib/family-budget-live"},
	} {
		got, err := ForEnvironment(want.Environment)
		if err != nil || got != want {
			t.Errorf("ForEnvironment(%q) = %+v, %v, want %+v", want.Environment, got, err, want)
		}
	}
}

func TestInvalidEnvironmentReturnsNoProfile(t *testing.T) {
	for _, name := range []string{"", "test", "live", " LIVE", "TEST ", "PROD"} {
		cfg, err := ForEnvironment(name)
		if err == nil || cfg != (Config{}) {
			t.Errorf("ForEnvironment(%q) = %+v, %v, want empty config and error", name, cfg, err)
		}
	}
}
