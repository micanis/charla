package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(filepath.Join(dir, "missing.toml"))
	if err != nil || cfg.BusyBehavior != BusyAsk {
		t.Fatalf("defaults = %+v %v", cfg, err)
	}
	p := filepath.Join(dir, "c.toml")
	os.WriteFile(p, []byte("busy_behavior = \"queue\"\nglamour = \"dracula\"\n[theme]\naccent = \"#ff0000\"\n"), 0o600)
	cfg, err = Load(p)
	if err != nil || cfg.BusyBehavior != BusyQueue || cfg.Theme.Accent != "#ff0000" || cfg.Glamour != "dracula" {
		t.Fatalf("loaded = %+v %v", cfg, err)
	}
	os.WriteFile(p, []byte("busy_behavior = \"later\"\n"), 0o600)
	if _, err := Load(p); err == nil {
		t.Error("invalid busy_behavior accepted")
	}
}
