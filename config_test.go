package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigFileAndEnvironment(t *testing.T) {
	for _, key := range []string{"TG_TOKEN", "ALLOWED_USERS", "TIME_ZONE", "WAKE_DB_PATH", "TG_PROXY"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("# Local settings\nTG_TOKEN=file-token\nALLOWED_USERS=42, 43\nTIME_ZONE=Europe/Berlin\nTG_PROXY=http://127.0.0.1:12334\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TG_TOKEN", "env-token")
	cfg, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.token != "env-token" || !cfg.allowed[42] || !cfg.allowed[43] || len(cfg.allowed) != 2 || cfg.zone.String() != "Europe/Berlin" {
		t.Fatal("config did not combine the environment override with file settings")
	}
	if cfg.proxy == nil || cfg.proxy.Host != "127.0.0.1:12334" {
		t.Fatal("Telegram proxy was not read from .env")
	}
	t.Setenv("TG_PROXY", "not-a-url")
	if _, err := readConfig(path); err == nil {
		t.Fatal("invalid proxy URL was accepted")
	}
	t.Setenv("TG_PROXY", "")
	t.Setenv("ALLOWED_USERS", "")
	if _, err := readConfig(path); err == nil {
		t.Fatal("an empty allowlist must not permit running")
	}
}
