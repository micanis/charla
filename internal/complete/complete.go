// Package complete produces the "/" command and "@" file suggestions.
package complete

import (
	"sort"
	"strings"

	"github.com/sahilm/fuzzy"

	"github.com/micanis/charla/internal/protocol"
)

// MaxCandidates caps the popup length.
const MaxCandidates = 8

// Source tells where a candidate comes from.
type Source int

const (
	FromCharla Source = iota
	FromAgent
	FromSkill
	FromFile
)

// Candidate is one suggestion.
type Candidate struct {
	// Replace is the text that replaces the token being completed.
	Replace     string
	Label       string
	Hint        string
	Description string
	Source      Source
}

// CharlaCommand is a command handled by charla itself.
type CharlaCommand struct {
	Name        string
	Args        string
	Description string
}

// CharlaCommands are charla's own commands. They win over agent commands of
// the same name; "//name" sends "/name" to the agent instead.
var CharlaCommands = []CharlaCommand{
	{"exit", "", "charla を終了する"},
	{"new", "", "同じプロバイダ・フォルダで新しいエージェントを始める"},
	{"switch", "[id]", "別のエージェントに切り替える"},
	{"agents", "", "エージェントの一覧を表示する"},
	{"model", "[model]", "モデルを表示・変更する"},
	{"mode", "[mode]", "モードを表示・変更する"},
}

// Input is how a line of input should be handled.
type Input struct {
	// Charla is set when the input is a charla command.
	Charla string
	Args   string
	// Text is what to send to the agent otherwise.
	Text string
}

// Classify decides whether input is a charla command or text for the agent.
func Classify(input string) Input {
	trimmed := strings.TrimSpace(input)
	if strings.HasPrefix(trimmed, "//") {
		return Input{Text: trimmed[1:]}
	}
	if strings.HasPrefix(trimmed, "/") {
		name, args, _ := strings.Cut(trimmed[1:], " ")
		for _, c := range CharlaCommands {
			if c.Name == name {
				return Input{Charla: name, Args: strings.TrimSpace(args)}
			}
		}
	}
	return Input{Text: input}
}

// Slash returns command suggestions for input when it is a "/" token being
// typed (no space yet). ok is false when the popup should not show.
func Slash(input string, agent []protocol.Command) (cands []Candidate, ok bool) {
	if !strings.HasPrefix(input, "/") || strings.ContainsAny(input, " \n") {
		return nil, false
	}
	agentOnly := strings.HasPrefix(input, "//")
	query := strings.TrimLeft(input, "/")
	prefix := "/"
	if agentOnly {
		prefix = "//"
	}

	var all []Candidate
	shadowed := map[string]bool{}
	if !agentOnly {
		for _, c := range CharlaCommands {
			all = append(all, Candidate{Replace: "/" + c.Name, Label: "/" + c.Name, Hint: c.Args, Description: c.Description, Source: FromCharla})
			shadowed[c.Name] = true
		}
	}
	for _, c := range agent {
		if shadowed[c.Name] {
			// Reachable through "//name".
			continue
		}
		src := FromAgent
		if c.Kind == "skill" {
			src = FromSkill
		}
		all = append(all, Candidate{Replace: prefix + c.Name, Label: prefix + c.Name, Hint: c.ArgumentHint, Description: c.Description, Source: src})
	}
	return rank(query, all, func(c Candidate) string { return strings.TrimLeft(c.Label, "/") }), true
}

// AtToken returns the "@..." token at the end of input, if any.
func AtToken(input string) (token string, ok bool) {
	i := strings.LastIndexAny(input, " \t\n")
	tok := input[i+1:]
	if !strings.HasPrefix(tok, "@") {
		return "", false
	}
	return tok, true
}

// Files returns file suggestions for an "@query" token.
func Files(token string, files []string) []Candidate {
	query := strings.TrimPrefix(token, "@")
	all := make([]Candidate, len(files))
	for i, f := range files {
		all[i] = Candidate{Replace: "@" + f, Label: f, Source: FromFile}
	}
	return rank(query, all, func(c Candidate) string { return c.Label })
}

// rank filters by fuzzy match; an empty query keeps the original order.
func rank(query string, all []Candidate, key func(Candidate) string) []Candidate {
	if query == "" {
		return head(all)
	}
	keys := make([]string, len(all))
	for i, c := range all {
		keys[i] = key(c)
	}
	matches := fuzzy.Find(query, keys)
	// Prefix matches first, then fuzzy score.
	sort.SliceStable(matches, func(a, b int) bool {
		pa := strings.HasPrefix(matches[a].Str, query)
		pb := strings.HasPrefix(matches[b].Str, query)
		if pa != pb {
			return pa
		}
		return matches[a].Score > matches[b].Score
	})
	out := make([]Candidate, 0, min(len(matches), MaxCandidates))
	for _, m := range matches {
		out = append(out, all[m.Index])
	}
	return head(out)
}

func head(c []Candidate) []Candidate {
	if len(c) > MaxCandidates {
		return c[:MaxCandidates]
	}
	return c
}
