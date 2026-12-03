package complete

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/micanis/charla/internal/protocol"
)

func TestClassify(t *testing.T) {
	tests := map[string]Input{
		"hello":           {Text: "hello"},
		"/exit":           {Charla: "exit"},
		"/model  gpt-5 ":  {Charla: "model", Args: "gpt-5"},
		"//model x":       {Text: "/model x"},
		"/compact":        {Text: "/compact"},
		"/review focus a": {Text: "/review focus a"},
	}
	for in, want := range tests {
		if got := Classify(in); got != want {
			t.Errorf("Classify(%q) = %+v, want %+v", in, got, want)
		}
	}
}

var agentCmds = []protocol.Command{
	{Name: "compact", Description: "Compact the conversation"},
	{Name: "model", Description: "agent model picker"},
	{Name: "review", Description: "Review code", Kind: "skill"},
}

func labels(c []Candidate) []string {
	var s []string
	for _, x := range c {
		s = append(s, x.Label)
	}
	return s
}

func TestSlash(t *testing.T) {
	if _, ok := Slash("hello", agentCmds); ok {
		t.Error("popup for plain text")
	}
	if _, ok := Slash("/compact now", agentCmds); ok {
		t.Error("popup after a space")
	}
	all, _ := Slash("/", agentCmds)
	got := labels(all)
	// charla's /model shadows the agent's; the agent's is not listed.
	if slices.Contains(got[len(CharlaCommands):], "/model") || !slices.Contains(got, "/compact") {
		t.Errorf("all = %v", got)
	}
	agentOnly, _ := Slash("//mo", agentCmds)
	if l := labels(agentOnly); len(l) != 1 || l[0] != "//model" {
		t.Errorf("//mo = %v", l)
	}
	rv, _ := Slash("/rev", agentCmds)
	if len(rv) == 0 || rv[0].Label != "/review" || rv[0].Source != FromSkill {
		t.Errorf("/rev = %+v", rv)
	}
}

func TestAtAndFiles(t *testing.T) {
	if tok, ok := AtToken("look at @src/ma"); !ok || tok != "@src/ma" {
		t.Errorf("AtToken = %q %v", tok, ok)
	}
	if _, ok := AtToken("mail me@x.com later"); ok {
		t.Error("@ inside a word matched")
	}
	c := Files("@main", []string{"README.md", "cmd/charla/main.go", "internal/ui/chat.go"})
	if len(c) == 0 || c[0].Replace != "@cmd/charla/main.go" {
		t.Errorf("Files = %+v", c)
	}
}

func TestWalkFilesHonorsGitignore(t *testing.T) {
	dir := t.TempDir()
	write := func(p string) {
		full := filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte("x"), 0o644)
	}
	write(".gitignore")
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.log\nbuild/\n/secret.txt\n"), 0o644)
	write("a.go")
	write("debug.log")
	write("build/out.bin")
	write("secret.txt")
	write("sub/secret.txt")
	write("node_modules/x/index.js")

	got := walkFiles(dir)
	slices.Sort(got)
	want := []string{".gitignore", "a.go", "sub/secret.txt"}
	if !slices.Equal(got, want) {
		t.Errorf("walkFiles = %v, want %v", got, want)
	}
}
