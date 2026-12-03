package main

import "testing"

func TestParseArgs(t *testing.T) {
	isProvider := func(s string) bool { return s == "claude" || s == "codex" || s == "opencode" }
	tests := []struct {
		args []string
		want Launch
		err  bool
	}{
		{nil, Launch{Mode: ModePickAll}, false},
		{[]string{"8a69ed9e"}, Launch{Mode: ModeID, ID: "8a69ed9e"}, false},
		{[]string{"codex"}, Launch{Provider: "codex", Mode: ModeNew}, false},
		{[]string{"codex", "resume"}, Launch{Provider: "codex", Mode: ModePick}, false},
		{[]string{"codex", "resume", "--last"}, Launch{Provider: "codex", Mode: ModeLast}, false},
		{[]string{"codex", "resume", "abc"}, Launch{Provider: "codex", Mode: ModeID, ID: "abc"}, false},
		{[]string{"claude"}, Launch{Provider: "claude", Mode: ModeNew}, false},
		{[]string{"claude", "-c"}, Launch{Provider: "claude", Mode: ModeLast}, false},
		{[]string{"claude", "--continue"}, Launch{Provider: "claude", Mode: ModeLast}, false},
		{[]string{"claude", "-r"}, Launch{Provider: "claude", Mode: ModePick}, false},
		{[]string{"claude", "-r", "abc"}, Launch{Provider: "claude", Mode: ModeID, ID: "abc"}, false},
		{[]string{"claude", "--resume", "abc", "-m", "opus"}, Launch{Provider: "claude", Mode: ModeID, ID: "abc", Model: "opus"}, false},
		{[]string{"--model=gpt-5", "codex"}, Launch{Provider: "codex", Mode: ModeNew, Model: "gpt-5"}, false},
		{[]string{"opencode", "resume", "--last", "--host", "h:1", "--home", "/p"}, Launch{Provider: "opencode", Mode: ModeLast, Host: "h:1", Home: "/p"}, false},
		{[]string{"--version"}, Launch{Version: true}, false},
		{[]string{"claude", "resume"}, Launch{}, true},
		{[]string{"claude", "--last"}, Launch{}, true},
		{[]string{"claude", "-c", "-r"}, Launch{}, true},
		{[]string{"codex", "-c"}, Launch{}, true},
		{[]string{"codex", "--last"}, Launch{}, true},
		{[]string{"codex", "resume", "--last", "abc"}, Launch{}, true},
		{[]string{"codex", "start"}, Launch{}, true},
		{[]string{"-c"}, Launch{}, true},
		{[]string{"nope", "resume"}, Launch{}, true},
		{[]string{"--wat"}, Launch{}, true},
		{[]string{"claude", "-m"}, Launch{}, true},
	}
	for _, tt := range tests {
		got, err := parseArgs(tt.args, isProvider)
		if (err != nil) != tt.err {
			t.Errorf("%v: err = %v", tt.args, err)
			continue
		}
		if !tt.err && got != tt.want {
			t.Errorf("%v: got %+v want %+v", tt.args, got, tt.want)
		}
	}
}
