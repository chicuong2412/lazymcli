package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUpdateSettings(t *testing.T) {
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, t.TempDir())
	}
	if cfg, err := Load(); err != nil || cfg.Updates.Mode != "notify" || cfg.Updates.CacheMaxAge != time.Hour {
		t.Fatalf("unexpected defaults: %+v, %v", cfg, err)
	}
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("updates:\n  mode: auto\n  cacheMaxAge: 2h30m\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(); err != nil || cfg.Updates.Mode != "auto" || cfg.Updates.CacheMaxAge != 150*time.Minute {
		t.Fatalf("unexpected config: %+v, %v", cfg, err)
	}
}
