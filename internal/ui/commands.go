package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/micanis/charla/internal/agents"
	"github.com/micanis/charla/internal/protocol"
)

// charlaCommand runs one of charla's own slash commands.
func (c *Chat) charlaCommand(name, args string) tea.Cmd {
	switch name {
	case "exit":
		_, cmd := c.quit()
		return cmd
	case "new":
		c.result = Result{Action: ActNew}
		return tea.Sequence(c.flushAll(), tea.Quit)
	case "switch":
		c.result = Result{Action: ActSwitch, Target: args}
		return tea.Sequence(c.flushAll(), tea.Quit)
	case "agents":
		return c.listAgents()
	case "model":
		if args == "" {
			return c.listModels()
		}
		return c.setModel(args)
	case "mode":
		if args == "" {
			return tea.Println(c.modesText())
		}
		return c.setMode(args)
	}
	return nil
}

func (c *Chat) request(typ string, body, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return c.d.Daemon.Request(ctx, typ, body, out)
}

func (c *Chat) listAgents() tea.Cmd {
	return func() tea.Msg {
		list, err := agents.List(context.Background(), c.d.Daemon, "")
		if err != nil {
			return printMsg(c.s.Error.Render("一覧を取得できませんでした: " + err.Error()))
		}
		agents.Sort(list, c.d.Cwd)
		var b strings.Builder
		b.WriteString(c.s.Dim.Render("エージェント一覧（/switch <id> で切り替え）"))
		for _, a := range list {
			b.WriteString("\n" + agentRow(c.s, &a, c.d.Cwd, a.ID == c.agent.ID))
		}
		return printMsg(b.String())
	}
}

func (c *Chat) listModels() tea.Cmd {
	provider, cwd, current := c.agent.Provider, c.agent.Cwd, c.agent.ModelName()
	return func() tea.Msg {
		var r protocol.ListModelsResponse
		if err := c.request("list_provider_models_request", protocol.ListModelsRequest{Provider: provider, Cwd: cwd}, &r); err != nil {
			return printMsg(c.s.Error.Render("モデル一覧を取得できませんでした: " + err.Error()))
		}
		var b strings.Builder
		b.WriteString(c.s.Dim.Render("モデル（/model <id> で変更）"))
		for _, m := range r.Models {
			mark := "  "
			if m.ID == current {
				mark = c.s.Accent.Render("● ")
			}
			line := mark + m.ID
			if m.Label != "" && m.Label != m.ID {
				line += "  " + c.s.Dim.Render(m.Label)
			}
			b.WriteString("\n" + line)
		}
		return printMsg(b.String())
	}
}

func (c *Chat) setModel(model string) tea.Cmd {
	id := c.agent.ID
	return func() tea.Msg {
		var r protocol.SetResponse
		if err := c.request("set_agent_model_request", protocol.SetModelRequest{AgentID: id, ModelID: &model}, &r); err != nil {
			return printMsg(c.s.Error.Render("モデルを変更できませんでした: " + err.Error()))
		}
		return printMsg(c.s.Dim.Render("モデルを "+model+" にしました") + noticeText(c.s, r))
	}
}

func (c *Chat) modesText() string {
	var b strings.Builder
	b.WriteString(c.s.Dim.Render("モード（/mode <id> か Shift+Tab で変更）"))
	for _, m := range c.agent.AvailableModes {
		mark := "  "
		if m.ID == c.agent.ModeID() {
			mark = c.s.Accent.Render("● ")
		}
		line := mark + m.ID
		if m.Label != "" && m.Label != m.ID {
			line += "  " + c.s.Dim.Render(m.Label)
		}
		b.WriteString("\n" + line)
	}
	return b.String()
}

func (c *Chat) setMode(arg string) tea.Cmd {
	modeID := arg
	for _, m := range c.agent.AvailableModes {
		if strings.EqualFold(m.ID, arg) || strings.EqualFold(m.Label, arg) {
			modeID = m.ID
		}
	}
	id := c.agent.ID
	return func() tea.Msg {
		var r protocol.SetResponse
		if err := c.request("set_agent_mode_request", protocol.SetModeRequest{AgentID: id, ModeID: modeID}, &r); err != nil {
			return printMsg(c.s.Error.Render("モードを変更できませんでした: " + err.Error()))
		}
		return printMsg(c.s.Dim.Render("モードを "+modeID+" にしました") + noticeText(c.s, r))
	}
}

// cycleMode switches to the next available mode, like Shift+Tab in Claude Code.
func (c *Chat) cycleMode() tea.Cmd {
	modes := c.agent.AvailableModes
	if len(modes) < 2 {
		return nil
	}
	i := slices.IndexFunc(modes, func(m protocol.AgentMode) bool { return m.ID == c.agent.ModeID() })
	return c.setMode(modes[(i+1)%len(modes)].ID)
}

func noticeText(s Styles, r protocol.SetResponse) string {
	if r.Notice == nil || r.Notice.Message == "" {
		return ""
	}
	return "\n" + s.Warn.Render("  "+r.Notice.Message)
}

// agentRow is one line of an agent list.
func agentRow(s Styles, a *protocol.AgentSnapshot, cwd string, current bool) string {
	mark := "  "
	if current {
		mark = s.Accent.Render("▸ ")
	}
	title := a.TitleText()
	if title == "" {
		title = "(無題)"
	}
	where := a.Cwd
	if a.Cwd == cwd {
		where = "."
	}
	return fmt.Sprintf("%s%s %s  %s  %s  %s  %s", mark, statusDot(s, a.Status), s.Bold.Render(shortID(a.ID)),
		a.Provider, truncate(title, 40), s.Dim.Render(truncate(where, 40)), s.Dim.Render(ago(a.UpdatedAt)))
}

func statusDot(s Styles, status string) string {
	switch status {
	case protocol.StatusRunning:
		return s.Accent.Render("●")
	case protocol.StatusError:
		return s.Error.Render("●")
	case protocol.StatusIdle:
		return s.OK.Render("●")
	}
	return s.Dim.Render("○")
}

func ago(ts string) string {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "たった今"
	case d < time.Hour:
		return fmt.Sprintf("%d分前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d時間前", int(d.Hours()))
	}
	return fmt.Sprintf("%d日前", int(d.Hours()/24))
}
