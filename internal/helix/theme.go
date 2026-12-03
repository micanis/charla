// Package helix reads colors from the user's Helix editor theme so charla
// can match it.
package helix

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Style is one resolved theme scope. Colors are lipgloss colors: "#rrggbb"
// or an ANSI number; "" means unset.
type Style struct {
	Fg, Bg    string
	Modifiers []string
}

// Has reports whether the style has the modifier (e.g. "bold", "italic").
func (s Style) Has(mod string) bool {
	for _, m := range s.Modifiers {
		if m == mod {
			return true
		}
	}
	return false
}

// Theme is a loaded Helix theme with palette references resolved.
type Theme struct {
	Name   string
	scopes map[string]Style
}

// Get returns the style for scope, falling back to its parents the way
// Helix does ("markup.heading.1" → "markup.heading" → "markup").
func (t *Theme) Get(scope string) (Style, bool) {
	for {
		if s, ok := t.scopes[scope]; ok {
			return s, true
		}
		i := strings.LastIndexByte(scope, '.')
		if i < 0 {
			return Style{}, false
		}
		scope = scope[:i]
	}
}

// Fg returns the foreground of the first scope that has one.
func (t *Theme) Fg(scopes ...string) string {
	for _, sc := range scopes {
		if s, ok := t.Get(sc); ok && s.Fg != "" {
			return s.Fg
		}
	}
	return ""
}

// Bg returns the background of the first scope that has one.
func (t *Theme) Bg(scopes ...string) string {
	for _, sc := range scopes {
		if s, ok := t.Get(sc); ok && s.Bg != "" {
			return s.Bg
		}
	}
	return ""
}

// ConfigDir is Helix's config directory ($XDG_CONFIG_HOME/helix or ~/.config/helix).
func ConfigDir() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "helix")
}

// ConfiguredTheme returns the theme name set in Helix's config.toml.
// dark picks between the light / dark variants of an adaptive theme.
func ConfiguredTheme(dark bool) (string, error) {
	var cfg struct {
		Theme any `toml:"theme"`
	}
	if _, err := toml.DecodeFile(filepath.Join(ConfigDir(), "config.toml"), &cfg); err != nil {
		return "", err
	}
	switch v := cfg.Theme.(type) {
	case string:
		return v, nil
	case map[string]any:
		key := "light"
		if dark {
			key = "dark"
		}
		for _, k := range []string{key, "fallback"} {
			if s, ok := v[k].(string); ok && s != "" {
				return s, nil
			}
		}
	}
	return "", errors.New("Helix の config.toml に theme がありません")
}

// themeDirs are searched in Helix's order: user themes first, then runtime.
func themeDirs() []string {
	dirs := []string{filepath.Join(ConfigDir(), "themes")}
	if rt := os.Getenv("HELIX_RUNTIME"); rt != "" {
		dirs = append(dirs, filepath.Join(rt, "themes"))
	}
	return append(dirs, filepath.Join(ConfigDir(), "runtime", "themes"))
}

type rawTheme struct {
	inherits string
	palette  map[string]string
	scopes   map[string]any
}

func readTheme(name string) (*rawTheme, error) {
	for _, dir := range themeDirs() {
		var m map[string]any
		_, err := toml.DecodeFile(filepath.Join(dir, name+".toml"), &m)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("Helix テーマ %s: %w", name, err)
		}
		r := &rawTheme{palette: map[string]string{}, scopes: map[string]any{}}
		for k, v := range m {
			switch k {
			case "inherits":
				r.inherits, _ = v.(string)
			case "palette":
				if p, ok := v.(map[string]any); ok {
					for pk, pv := range p {
						if s, ok := pv.(string); ok {
							r.palette[pk] = s
						}
					}
				}
			default:
				r.scopes[k] = v
			}
		}
		return r, nil
	}
	return nil, fmt.Errorf("Helix テーマ %s が見つかりません", name)
}

// Load reads a theme by name, following "inherits". Built-in themes that
// are not on disk (such as "default") are skipped as parents.
func Load(name string) (*Theme, error) {
	var chain []*rawTheme
	seen := map[string]bool{}
	for n := name; n != "" && !seen[n]; {
		seen[n] = true
		r, err := readTheme(n)
		if err != nil {
			if len(chain) == 0 {
				return nil, err
			}
			break
		}
		chain = append(chain, r)
		n = r.inherits
	}

	// Parents first, so children override both palette and scopes.
	palette := map[string]string{}
	raw := map[string]any{}
	for i := len(chain) - 1; i >= 0; i-- {
		for k, v := range chain[i].palette {
			palette[k] = v
		}
		for k, v := range chain[i].scopes {
			raw[k] = v
		}
	}

	t := &Theme{Name: name, scopes: map[string]Style{}}
	color := func(v any) string {
		s, _ := v.(string)
		return resolveColor(s, palette)
	}
	for scope, v := range raw {
		var st Style
		switch v := v.(type) {
		case string:
			st.Fg = color(v)
		case map[string]any:
			st.Fg, st.Bg = color(v["fg"]), color(v["bg"])
			if mods, ok := v["modifiers"].([]any); ok {
				for _, m := range mods {
					if s, ok := m.(string); ok {
						st.Modifiers = append(st.Modifiers, s)
					}
				}
			}
		default:
			continue
		}
		t.scopes[scope] = st
	}
	return t, nil
}

// ansiNames maps Helix's named terminal colors to ANSI numbers.
var ansiNames = map[string]string{
	"black": "0", "red": "1", "green": "2", "yellow": "3", "blue": "4", "magenta": "5", "cyan": "6",
	"light-gray": "7", "gray": "8", "light-red": "9", "light-green": "10", "light-yellow": "11",
	"light-blue": "12", "light-magenta": "13", "light-cyan": "14", "white": "15",
}

func resolveColor(s string, palette map[string]string) string {
	for range 8 { // palette entries may refer to each other
		p, ok := palette[s]
		if !ok {
			break
		}
		s = p
	}
	switch {
	case strings.HasPrefix(s, "#"):
		return s
	case ansiNames[s] != "":
		return ansiNames[s]
	}
	return ""
}
