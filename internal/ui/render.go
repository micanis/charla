package ui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/micanis/charla/internal/protocol"
)

const (
	detailMaxLines = 60
	toolArgMax     = 100
)

// toolTitle returns the display name and one-line argument of a tool call.
func toolTitle(item *protocol.TimelineItem, cwd string) (name, arg string) {
	name = item.Name
	d := item.Detail
	if d == nil {
		return name, ""
	}
	switch d.Type {
	case "shell":
		name, arg = "Shell", firstLine(d.Command)
	case "read":
		name, arg = "Read", relPath(d.FilePath, cwd)
	case "edit":
		name, arg = "Edit", relPath(d.FilePath, cwd)
	case "write":
		name, arg = "Write", relPath(d.FilePath, cwd)
	case "search":
		name, arg = "Search", d.Query
	case "fetch":
		name, arg = "Fetch", d.URL
	case "sub_agent":
		name, arg = "Agent", d.Description
	case "plain_text":
		if d.Label != "" {
			arg = d.Label
		} else {
			arg = firstLine(d.Text)
		}
	case "plan":
		name = "Plan"
	case "unknown":
		arg = compactJSON(d.Input)
	}
	if name == "" {
		name = "Tool"
	}
	return name, truncate(arg, toolArgMax)
}

// toolDetailText is the expanded view of a tool call (Ctrl+O).
func toolDetailText(item *protocol.TimelineItem) string {
	var b strings.Builder
	if d := item.Detail; d != nil {
		switch d.Type {
		case "shell":
			fmt.Fprintf(&b, "$ %s\n%s", d.Command, d.OutputText())
			if d.ExitCode != nil {
				fmt.Fprintf(&b, "\n(exit %v)", *d.ExitCode)
			}
		case "edit":
			if d.UnifiedDiff != "" {
				b.WriteString(d.UnifiedDiff)
			} else {
				for l := range strings.SplitSeq(d.OldString, "\n") {
					b.WriteString("- " + l + "\n")
				}
				for l := range strings.SplitSeq(d.NewString, "\n") {
					b.WriteString("+ " + l + "\n")
				}
			}
		case "read", "write":
			b.WriteString(d.Content)
		case "search":
			b.WriteString(d.Content)
		case "fetch":
			b.WriteString(d.Result)
		case "plan", "plain_text":
			b.WriteString(d.Text)
		case "sub_agent":
			b.WriteString(d.Description)
		default:
			if in := compactJSON(d.Input); in != "" {
				b.WriteString("input: " + in + "\n")
			}
			if out := d.OutputText(); out != "" {
				b.WriteString("output: " + out)
			}
		}
	}
	if e := item.ErrorText(); e != "" {
		b.WriteString("\nerror: " + e)
	}
	return clipLines(strings.TrimRight(b.String(), "\n"), detailMaxLines)
}

// toolLine is the one-line summary printed when a tool call finishes.
func toolLine(s Styles, item *protocol.TimelineItem, cwd string) string {
	name, arg := toolTitle(item, cwd)
	var mark string
	switch item.Status {
	case "failed":
		mark = s.Error.Render("✗")
	case "canceled", "running":
		// running here means the turn ended before the tool reported back.
		mark = s.Dim.Render("○")
	default:
		mark = s.OK.Render("●")
	}
	line := mark + " " + s.Bold.Render(name)
	if arg != "" {
		line += "  " + s.Dim.Render(arg)
	}
	if item.Status == "failed" {
		if e := firstLine(item.ErrorText()); e != "" {
			line += "\n  " + s.Error.Render("└ "+truncate(e, toolArgMax))
		}
	}
	return line
}

// userLine renders a user message. remote marks messages sent from another device.
func userLine(s Styles, text string, remote bool) string {
	prefix := s.User.Render("you>")
	if remote {
		prefix = s.Remote.Render("📱 you>")
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i := 1; i < len(lines); i++ {
		lines[i] = "     " + lines[i]
	}
	return prefix + " " + strings.Join(lines, "\n")
}

// todoLines renders a todo list.
func todoLines(s Styles, items []protocol.TodoItem) string {
	var b strings.Builder
	b.WriteString(s.Dim.Render("☰ Todo"))
	for _, it := range items {
		box := "☐"
		style := s.Dim
		switch {
		case it.Completed || it.Status == "completed":
			box, style = "☑", s.OK
		case it.Status == "in_progress":
			box, style = "◐", s.Accent
		}
		b.WriteString("\n  " + style.Render(box+" "+it.Text))
	}
	return b.String()
}

// thoughtLine is the collapsed form of a finished reasoning block.
func thoughtLine(s Styles, d time.Duration) string {
	if d <= 0 {
		return s.Dim.Render("✻ 考えました (Ctrl+O で表示)")
	}
	return s.Dim.Render(fmt.Sprintf("✻ %s 考えました (Ctrl+O で表示)", formatDuration(d)))
}

// renderEntry renders one projected history entry for printing.
func renderEntry(s Styles, md *markdown, e *protocol.TimelineEntry, cwd string) string {
	it := &e.Item
	switch it.Type {
	case protocol.ItemUserMessage:
		return userLine(s, it.Text, false)
	case protocol.ItemAssistantMessage:
		return md.Render(it.Text)
	case protocol.ItemReasoning:
		return thoughtLine(s, 0)
	case protocol.ItemToolCall:
		return toolLine(s, it, cwd)
	case protocol.ItemTodo:
		return todoLines(s, it.Items)
	default:
		return miscLine(s, it)
	}
}

// miscLine renders error / notification / compaction items; "" to skip.
func miscLine(s Styles, it *protocol.TimelineItem) string {
	switch it.Type {
	case protocol.ItemError:
		return s.Error.Render("✗ " + it.Message)
	case protocol.ItemNotification:
		switch it.Level {
		case "error":
			return s.Error.Render("! " + it.Message)
		case "warning":
			return s.Warn.Render("! " + it.Message)
		}
		return s.Dim.Render("· " + it.Message)
	case protocol.ItemCompaction:
		if it.Status == "completed" {
			return s.Dim.Render("· 会話を圧縮しました")
		}
		return ""
	}
	return ""
}

func formatDuration(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%d秒", int(d.Seconds()))
	}
	return fmt.Sprintf("%d分%02d秒", int(d.Minutes()), int(d.Seconds())%60)
}

func relPath(p, cwd string) string {
	if cwd != "" {
		if r, err := filepath.Rel(cwd, p); err == nil && !strings.HasPrefix(r, "..") {
			return r
		}
	}
	return p
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func clipLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[:n], "\n") + fmt.Sprintf("\n… (%d 行省略)", len(lines)-n)
}

func compactJSON(r json.RawMessage) string {
	if len(r) == 0 || string(r) == "null" {
		return ""
	}
	var v any
	if json.Unmarshal(r, &v) != nil {
		return string(r)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func trimBlankLines(s string) string {
	lines := strings.Split(s, "\n")
	start, end := 0, len(lines)
	for start < end && strings.TrimSpace(stripANSI(lines[start])) == "" {
		start++
	}
	for end > start && strings.TrimSpace(stripANSI(lines[end-1])) == "" {
		end--
	}
	return strings.Join(lines[start:end], "\n")
}

func stripANSI(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == 0x1b:
			in = true
		case in && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'):
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}
