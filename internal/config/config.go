// Package config loads $XDG_CONFIG_HOME/charla/config.toml.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// Behaviors for input sent while the agent is running.
const (
	BusyAsk       = "ask"
	BusyInterrupt = "interrupt"
	BusyQueue     = "queue"
)

// Config is the user configuration. Every field is optional.
type Config struct {
	// BusyBehavior decides what happens when you send while a turn is
	// running: "ask" (default, choose each time with queue preselected),
	// "interrupt" or "queue".
	BusyBehavior string `toml:"busy_behavior"`
	// Theme overrides colors; values are lipgloss colors ("#rrggbb" or ANSI numbers).
	Theme Theme `toml:"theme"`
	// Glamour is a glamour style name ("dark", "light", "dracula", ...) or a
	// path to a JSON style. Empty means detect from the terminal background.
	Glamour string `toml:"glamour"`
	// HelixTheme takes colors from a Helix theme: empty uses the theme in
	// Helix's config.toml, "off" disables it, anything else is a theme name.
	// Theme overrides still win.
	HelixTheme string `toml:"helix_theme"`
}

type Theme struct {
	Accent string `toml:"accent"`
	Dim    string `toml:"dim"`
	User   string `toml:"user"`
	Remote string `toml:"remote"`
	Error  string `toml:"error"`
	OK     string `toml:"ok"`
	Warn   string `toml:"warn"`
}

// Path returns the config file location.
func Path() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "charla", "config.toml")
}

// Load reads the config file; a missing file yields the defaults.
func Load(path string) (Config, error) {
	cfg := Config{BusyBehavior: BusyAsk}
	if _, err := toml.DecodeFile(path, &cfg); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	switch cfg.BusyBehavior {
	case BusyAsk, BusyInterrupt, BusyQueue:
	default:
		return cfg, fmt.Errorf("%s: busy_behavior must be ask, interrupt or queue", path)
	}
	return cfg, nil
}
