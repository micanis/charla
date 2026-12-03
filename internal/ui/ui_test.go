package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/micanis/charla/internal/config"
	"github.com/micanis/charla/internal/protocol"
	"github.com/micanis/charla/internal/timeline"
)

func TestPermissionChoice(t *testing.T) {
	p := protocol.PermissionRequest{ID: "p", Actions: []protocol.PermissionAction{
		{ID: "allow_once", Label: "Allow", Behavior: "allow"},
		{ID: "allow_always", Label: "Always allow", Behavior: "allow"},
		{ID: "deny", Label: "Deny", Behavior: "deny"},
	}}
	for choice, want := range map[string]string{"yes": "allow_once", "always": "allow_always", "no": "deny"} {
		if r, _ := permissionChoice(p, choice); r.SelectedActionID != want {
			t.Errorf("%s -> %+v", choice, r)
		}
	}
	bare := protocol.PermissionRequest{ID: "q"}
	if r, _ := permissionChoice(bare, "always"); r.Behavior != "allow" || r.SelectedActionID != "" {
		t.Errorf("bare always -> %+v", r)
	}
	if r, _ := permissionChoice(bare, "no"); r.Behavior != "deny" {
		t.Errorf("bare no -> %+v", r)
	}
}

func TestToolTitle(t *testing.T) {
	it := &protocol.TimelineItem{Name: "Bash", Detail: &protocol.ToolDetail{Type: "shell", Command: "pnpm build\nmore"}}
	if n, a := toolTitle(it, "/w"); n != "Shell" || a != "pnpm build …" {
		t.Errorf("shell = %q %q", n, a)
	}
	it = &protocol.TimelineItem{Name: "Read", Detail: &protocol.ToolDetail{Type: "read", FilePath: "/w/src/a.go"}}
	if _, a := toolTitle(it, "/w"); a != "src/a.go" {
		t.Errorf("read arg = %q", a)
	}
	it = &protocol.TimelineItem{Name: "mcp__x"}
	if n, _ := toolTitle(it, ""); n != "mcp__x" {
		t.Errorf("no detail = %q", n)
	}
}

func newTestChat() *Chat {
	return newChat(ChatDeps{
		Agent:  protocol.AgentSnapshot{ID: "a1", Provider: "claude", Status: protocol.StatusIdle},
		Config: config.Config{BusyBehavior: config.BusyAsk},
		Styles: NewStyles(true, config.Theme{}, "notty"),
	})
}

func itemUpdate(it protocol.TimelineItem) timeline.Update {
	return timeline.Update{Kind: timeline.UpdEvent, Event: protocol.StreamEvent{Type: protocol.EventTimeline, Item: &it}}
}

func TestChatStreamState(t *testing.T) {
	c := newTestChat()
	c.onUpdate(timeline.Update{Kind: timeline.UpdEvent, Event: protocol.StreamEvent{Type: protocol.EventTurnStarted}})
	if !c.running {
		t.Fatal("turn_started did not mark running")
	}
	c.onUpdate(itemUpdate(protocol.TimelineItem{Type: protocol.ItemReasoning, Text: "hmm"}))
	c.onUpdate(itemUpdate(protocol.TimelineItem{Type: protocol.ItemAssistantMessage, MessageID: "m1", Text: "Hel"}))
	if c.reasoning != nil {
		t.Error("reasoning not flushed when the answer started")
	}
	c.onUpdate(itemUpdate(protocol.TimelineItem{Type: protocol.ItemAssistantMessage, MessageID: "m1", Text: "lo"}))
	if got := c.assistant.text.String(); got != "Hello" {
		t.Errorf("assistant = %q", got)
	}
	if !strings.Contains(c.View(), "Hello") {
		t.Error("live text not in view")
	}

	c.onUpdate(itemUpdate(protocol.TimelineItem{Type: protocol.ItemToolCall, CallID: "t1", Name: "Read", Status: "running", Detail: &protocol.ToolDetail{Type: "read", FilePath: "x"}}))
	if c.assistant != nil || len(c.toolOrder) != 1 {
		t.Errorf("tool start: assistant=%v tools=%v", c.assistant, c.toolOrder)
	}
	c.onUpdate(itemUpdate(protocol.TimelineItem{Type: protocol.ItemToolCall, CallID: "t1", Name: "Read", Status: "completed", Detail: &protocol.ToolDetail{Type: "read", FilePath: "x", Content: "body"}}))
	if len(c.toolOrder) != 0 || c.expand != "body" {
		t.Errorf("tool done: tools=%v expand=%q", c.toolOrder, c.expand)
	}

	c.onUpdate(timeline.Update{Kind: timeline.UpdEvent, Event: protocol.StreamEvent{Type: protocol.EventTurnCompleted}})
	if c.running {
		t.Error("still running after turn_completed")
	}
}

func TestChatPermissionsAndBusy(t *testing.T) {
	c := newTestChat()
	req := protocol.PermissionRequest{ID: "p1", Name: "Bash"}
	c.onUpdate(timeline.Update{Kind: timeline.UpdEvent, Event: protocol.StreamEvent{Type: protocol.EventPermissionRequested, Request: &req}})
	c.onUpdate(timeline.Update{Kind: timeline.UpdEvent, Event: protocol.StreamEvent{Type: protocol.EventPermissionRequested, Request: &req}})
	if len(c.perms) != 1 || !strings.Contains(c.View(), "[y]") {
		t.Fatalf("perms = %v", c.perms)
	}
	// Answered on the phone: the prompt closes.
	c.onUpdate(timeline.Update{Kind: timeline.UpdEvent, Event: protocol.StreamEvent{Type: protocol.EventPermissionResolved, RequestID: "p1"}})
	if len(c.perms) != 0 {
		t.Error("permission not cleared on resolve")
	}

	// Sending while running asks interrupt / queue.
	c.running = true
	c.input.SetValue("next step")
	c.submit()
	if c.busy == nil || c.busy.text != "next step" {
		t.Fatalf("busy = %+v", c.busy)
	}
}

func TestChatRemoteUserMessage(t *testing.T) {
	c := newTestChat()
	c.mine["mine-1"] = true
	if cmd := c.onItem(&protocol.TimelineItem{Type: protocol.ItemUserMessage, Text: "x", ClientMessageID: "mine-1"}); cmd != nil {
		t.Error("own message echoed again")
	}
	if cmd := c.onItem(&protocol.TimelineItem{Type: protocol.ItemUserMessage, Text: "from phone", MessageID: "other"}); cmd == nil {
		t.Error("remote message not printed")
	}
	if line := userLine(c.s, "hi", true); !strings.Contains(line, "📱") {
		t.Errorf("remote line = %q", line)
	}
}

func TestCompletionKeys(t *testing.T) {
	c := newTestChat()
	c.commands = []protocol.Command{{Name: "compact"}}
	c.input.SetValue("/comp")
	c.refreshCandidates()
	if len(c.cands) != 1 || !c.candidateChangesInput() {
		t.Fatalf("cands = %+v", c.cands)
	}
	c.applyCandidate()
	if c.input.Value() != "/compact " {
		t.Errorf("applied = %q", c.input.Value())
	}
}

func TestMarkdownStyleUsesTerminalBackground(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	for _, dark := range []bool{true, false} {
		s := NewStyles(dark, config.Theme{}, "")
		out := newMarkdown(s.Glamour, s.GlamourConfig, 80).Render("`code`\n\n```go\nx := 1\n```")
		if !strings.Contains(out, "\x1b[") {
			t.Fatalf("dark=%v: no color at all: %q", dark, out)
		}
		if strings.Contains(out, "[48;") {
			t.Errorf("dark=%v: code has a background: %q", dark, out)
		}
	}
}
