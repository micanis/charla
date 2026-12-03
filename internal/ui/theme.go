// Package ui is charla's terminal interface: an inline Bubble Tea program
// with the conversation printed above and the input box below.
package ui

import (
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/ansi"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"

	"github.com/micanis/charla/internal/config"
)

// Styles are the lipgloss styles used across the UI.
type Styles struct {
	Dark bool

	Accent  lipgloss.Style
	Dim     lipgloss.Style
	User    lipgloss.Style
	Remote  lipgloss.Style
	Error   lipgloss.Style
	OK      lipgloss.Style
	Warn    lipgloss.Style
	Bold    lipgloss.Style
	Status  lipgloss.Style
	Box     lipgloss.Style
	Select  lipgloss.Style
	Popup   lipgloss.Style
	Prompt  lipgloss.Style
	Glamour string
	// GlamourConfig, when set, is used instead of the Glamour style name.
	GlamourConfig *ansi.StyleConfig
}

// palette is charla's own set of colors for one background.
type palette struct {
	accent, dim, user, remote, err, ok, warn string
}

var (
	darkPalette  = palette{"#D7875F", "#808080", "#87AFD7", "#AF87D7", "#FF5F5F", "#87D787", "#FFD75F"}
	lightPalette = palette{"#AF5F00", "#8A8A8A", "#005F87", "#5F00AF", "#D70000", "#008700", "#AF8700"}
)

// NewStyles builds styles for the terminal background. Colors in t override
// charla's palette; glamourStyle, when set, replaces charla's Markdown style.
func NewStyles(dark bool, t config.Theme, glamourStyle string) Styles {
	p := lightPalette
	if dark {
		p = darkPalette
	}
	pick := func(override, def string) lipgloss.Color {
		if override != "" {
			return lipgloss.Color(override)
		}
		return lipgloss.Color(def)
	}
	accent := pick(t.Accent, p.accent)
	dim := pick(t.Dim, p.dim)
	user := pick(t.User, p.user)
	remote := pick(t.Remote, p.remote)
	errC := pick(t.Error, p.err)
	ok := pick(t.OK, p.ok)
	warn := pick(t.Warn, p.warn)

	var gc *ansi.StyleConfig
	if glamourStyle == "" {
		gc = markdownStyle(dark, string(accent), string(dim), string(user), string(remote))
	}
	return Styles{
		Dark:    dark,
		Accent:  lipgloss.NewStyle().Foreground(accent),
		Dim:     lipgloss.NewStyle().Foreground(dim),
		User:    lipgloss.NewStyle().Foreground(user).Bold(true),
		Remote:  lipgloss.NewStyle().Foreground(remote).Bold(true),
		Error:   lipgloss.NewStyle().Foreground(errC),
		OK:      lipgloss.NewStyle().Foreground(ok),
		Warn:    lipgloss.NewStyle().Foreground(warn),
		Bold:    lipgloss.NewStyle().Bold(true),
		Status:  lipgloss.NewStyle().Foreground(dim),
		Box:     lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(dim).Padding(0, 1),
		Select:  lipgloss.NewStyle().Foreground(accent).Bold(true),
		Popup:   lipgloss.NewStyle().PaddingLeft(2),
		Prompt:  lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(warn).Padding(0, 1),
		Glamour: glamourStyle,

		GlamourConfig: gc,
	}
}

// markdownStyle is glamour's dark or light style in charla's colors. Code
// sits on the terminal background: glamour's own backgrounds show up as
// dark blocks behind each token.
func markdownStyle(dark bool, accent, dim, link, code string) *ansi.StyleConfig {
	c := styles.LightStyleConfig
	if dark {
		c = styles.DarkStyleConfig
	}
	chroma := *c.CodeBlock.Chroma
	c.CodeBlock.Chroma = &chroma
	chroma.Background = ansi.StylePrimitive{}

	c.Heading.Color = &accent
	c.H1.Color, c.H1.BackgroundColor = &accent, nil
	c.BlockQuote.Color = &dim
	c.HorizontalRule.Color = &dim
	c.Link.Color = &link
	c.LinkText.Color = &link
	c.Code.Color, c.Code.BackgroundColor = &code, nil
	c.Code.Prefix, c.Code.Suffix = "", ""
	return &c
}

// markdown renders assistant messages.
type markdown struct {
	style string
	cfg   *ansi.StyleConfig
	width int
	r     *glamour.TermRenderer
}

// newMarkdown uses cfg when non-nil, otherwise the named style (or style file).
func newMarkdown(style string, cfg *ansi.StyleConfig, width int) *markdown {
	m := &markdown{style: style, cfg: cfg}
	m.SetWidth(width)
	return m
}

func (m *markdown) SetWidth(width int) {
	if width <= 0 {
		width = 80
	}
	if m.r != nil && width == m.width {
		return
	}
	m.width = width
	// Match lipgloss: glamour alone would always emit 24-bit color.
	opts := []glamour.TermRendererOption{glamour.WithWordWrap(width - 2), glamour.WithEmoji(), glamour.WithColorProfile(lipgloss.ColorProfile())}
	if m.cfg != nil {
		opts = append(opts, glamour.WithStyles(*m.cfg))
	} else if m.style == "dark" || m.style == "light" || m.style == "dracula" || m.style == "pink" || m.style == "notty" || m.style == "ascii" || m.style == "tokyo-night" {
		opts = append(opts, glamour.WithStandardStyle(m.style))
	} else {
		opts = append(opts, glamour.WithStylePath(m.style))
	}
	r, err := glamour.NewTermRenderer(opts...)
	if err == nil {
		m.r = r
	}
}

// Render formats markdown; on failure it returns the source unchanged.
func (m *markdown) Render(src string) string {
	if m.r == nil {
		return src
	}
	out, err := m.r.Render(src)
	if err != nil {
		return src
	}
	return trimBlankLines(out)
}
