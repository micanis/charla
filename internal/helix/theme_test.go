package helix

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadInheritsAndPalette(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HELIX_RUNTIME", "")
	themes := filepath.Join(dir, "helix", "themes")
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(themes, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("../config.toml", `theme = { dark = "child", light = "base" }`)
	write("base.toml", `
inherits = "default"
"comment" = "sky"
"error" = { fg = "red" }
[palette]
sky = "#000001"
`)
	write("child.toml", `
inherits = "base"
"markup.heading" = { fg = "sky", bg = "#123456", modifiers = ["bold"] }
"warning" = "light-yellow"
[palette]
sky = "#0000ff"
`)

	name, err := ConfiguredTheme(true)
	if err != nil || name != "child" {
		t.Fatalf("ConfiguredTheme = %q, %v", name, err)
	}
	th, err := Load(name)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ got, want string }{
		{th.Fg("comment"), "#0000ff"},          // parent scope, child palette
		{th.Fg("markup.heading.1"), "#0000ff"}, // scope fallback
		{th.Bg("markup.heading"), "#123456"},
		{th.Fg("error"), "1"}, // named ANSI color
		{th.Fg("warning"), "11"},
		{th.Fg("missing", "comment"), "#0000ff"}, // first scope that has one
		{th.Fg("missing"), ""},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	if s, _ := th.Get("markup.heading"); !s.Has("bold") {
		t.Error("bold modifier lost")
	}
	if _, err := Load("nope"); err == nil {
		t.Error("missing theme loaded")
	}
}
