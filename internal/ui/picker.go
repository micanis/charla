package ui

import (
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/micanis/charla/internal/protocol"
)

// ErrCanceled is returned when the user leaves the picker without choosing.
var ErrCanceled = errors.New("canceled")

const pickerRows = 12

// picker chooses one agent from a list; typing filters it.
type picker struct {
	s      Styles
	cwd    string
	title  string
	all    []protocol.AgentSnapshot
	shown  []protocol.AgentSnapshot
	filter string
	idx    int
	top    int
	chosen *protocol.AgentSnapshot
}

// PickAgent shows the picker and returns the chosen agent.
func PickAgent(s Styles, title, cwd string, agents []protocol.AgentSnapshot) (*protocol.AgentSnapshot, error) {
	if len(agents) == 0 {
		return nil, errors.New("再開できるエージェントがありません")
	}
	p := &picker{s: s, cwd: cwd, title: title, all: agents}
	p.apply()
	m, err := tea.NewProgram(p).Run()
	if err != nil {
		return nil, err
	}
	if c := m.(*picker).chosen; c != nil {
		return c, nil
	}
	return nil, ErrCanceled
}

func (p *picker) Init() tea.Cmd { return nil }

func (p *picker) apply() {
	p.shown = p.shown[:0]
	q := strings.ToLower(p.filter)
	for _, a := range p.all {
		hay := strings.ToLower(a.ID + " " + a.Provider + " " + a.TitleText() + " " + a.Cwd)
		if q == "" || strings.Contains(hay, q) {
			p.shown = append(p.shown, a)
		}
	}
	p.idx, p.top = 0, 0
}

func (p *picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return p, nil
	}
	switch k.String() {
	case "ctrl+c", "esc", "ctrl+d":
		return p, tea.Quit
	case "enter":
		if len(p.shown) > 0 {
			a := p.shown[p.idx]
			p.chosen = &a
		}
		return p, tea.Quit
	case "up", "ctrl+p":
		if p.idx > 0 {
			p.idx--
		}
	case "down", "ctrl+n":
		if p.idx < len(p.shown)-1 {
			p.idx++
		}
	case "backspace":
		if p.filter != "" {
			r := []rune(p.filter)
			p.filter = string(r[:len(r)-1])
			p.apply()
		}
	default:
		if k.Type == tea.KeyRunes || k.Type == tea.KeySpace {
			p.filter += string(k.Runes)
			p.apply()
		}
	}
	if p.idx < p.top {
		p.top = p.idx
	}
	if p.idx >= p.top+pickerRows {
		p.top = p.idx - pickerRows + 1
	}
	return p, nil
}

func (p *picker) View() string {
	if p.chosen != nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(p.s.Bold.Render(p.title) + "  " + p.s.Dim.Render("↑↓ で選択、Enter で決定、文字で絞り込み、Esc で中止") + "\n")
	b.WriteString(p.s.Accent.Render("› ") + p.filter + "\n")
	end := min(len(p.shown), p.top+pickerRows)
	for i := p.top; i < end; i++ {
		b.WriteString(agentRow(p.s, &p.shown[i], p.cwd, i == p.idx) + "\n")
	}
	if len(p.shown) == 0 {
		b.WriteString(p.s.Dim.Render("  該当なし") + "\n")
	} else if len(p.shown) > pickerRows {
		b.WriteString(p.s.Dim.Render("  …") + "\n")
	}
	return b.String()
}
