// Package ui is charla's terminal interface: an inline Bubble Tea program
// with the conversation printed above and the input box below.
package ui

import (
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/ansi"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"

	"github.com/micanis/charla/internal/config"
	"github.com/micanis/charla/internal/helix"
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

// NewStyles builds styles for the terminal background. Colors come from the
// config overrides first, then the Helix theme hx (may be nil), then defaults.
func NewStyles(dark bool, t config.Theme, glamourStyle string, hx *helix.Theme) Styles {
	if hx == nil {
		hx = &helix.Theme{}
	}
	pick := func(override, fromHelix, darkC, lightC string) lipgloss.Color {
		switch {
		case override != "":
			return lipgloss.Color(override)
		case fromHelix != "":
			return lipgloss.Color(fromHelix)
		case dark:
			return lipgloss.Color(darkC)
		}
		return lipgloss.Color(lightC)
	}
	accent := pick(t.Accent, hx.Bg("ui.menu.selected", "ui.cursor.primary"), "#D7875F", "#AF5F00")
	dim := pick(t.Dim, hx.Fg("ui.linenr", "comment"), "#808080", "#8A8A8A")
	user := pick(t.User, hx.Bg("ui.statusline.normal"), "#87AFD7", "#005F87")
	remote := pick(t.Remote, hx.Bg("ui.statusline.select"), "#AF87D7", "#5F00AF")
	errC := pick(t.Error, hx.Fg("error", "diff.minus"), "#FF5F5F", "#D70000")
	ok := pick(t.OK, hx.Fg("diff.plus", "string"), "#87D787", "#008700")
	warn := pick(t.Warn, hx.Fg("warning", "diff.delta"), "#FFD75F", "#AF8700")

	var gc *ansi.StyleConfig
	if glamourStyle == "" && hx.Name != "" {
		gc = helixGlamour(hx, dark)
	}
	if glamourStyle == "" {
		glamourStyle = "light"
		if dark {
			glamourStyle = "dark"
		}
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

// helixGlamour derives a glamour style from the Helix theme's markup and
// syntax scopes, on top of glamour's own dark or light style.
func helixGlamour(hx *helix.Theme, dark bool) *ansi.StyleConfig {
	c := styles.LightStyleConfig
	if dark {
		c = styles.DarkStyleConfig
	}
	chroma := *c.CodeBlock.Chroma
	c.CodeBlock.Chroma = &chroma

	set := func(dst **string, v string) {
		if v != "" {
			*dst = &v
		}
	}
	set(&c.Document.Color, hx.Fg("ui.text"))
	set(&c.Heading.Color, hx.Fg("markup.heading"))
	set(&c.H1.Color, hx.Fg("ui.statusline.normal"))
	set(&c.H1.BackgroundColor, hx.Bg("ui.statusline.normal"))
	set(&c.H6.Color, hx.Fg("markup.heading.6", "markup.heading"))
	set(&c.BlockQuote.Color, hx.Fg("markup.quote"))
	set(&c.Item.Color, hx.Fg("markup.list"))
	set(&c.Enumeration.Color, hx.Fg("markup.list"))
	set(&c.HorizontalRule.Color, hx.Fg("ui.linenr", "comment"))
	set(&c.Link.Color, hx.Fg("markup.link.url"))
	set(&c.LinkText.Color, hx.Fg("markup.link.text"))
	set(&c.Image.Color, hx.Fg("markup.link.url"))
	set(&c.ImageText.Color, hx.Fg("comment"))
	// Code sits on the terminal background, as in Helix: glamour's own
	// backgrounds show up as dark blocks behind each token.
	set(&c.Code.Color, hx.Fg("markup.raw.inline", "markup.raw"))
	c.Code.BackgroundColor = nil
	c.Code.Prefix, c.Code.Suffix = "", ""
	set(&c.CodeBlock.Color, hx.Fg("ui.text"))

	ch := c.CodeBlock.Chroma
	ch.Background = ansi.StylePrimitive{}
	set(&ch.Text.Color, hx.Fg("variable", "ui.text"))
	set(&ch.Error.Color, hx.Fg("error"))
	if hx.Fg("error") != "" {
		ch.Error.BackgroundColor = nil
	}
	set(&ch.Comment.Color, hx.Fg("comment"))
	set(&ch.CommentPreproc.Color, hx.Fg("keyword.directive", "keyword"))
	set(&ch.Keyword.Color, hx.Fg("keyword.control", "keyword"))
	set(&ch.KeywordReserved.Color, hx.Fg("keyword"))
	set(&ch.KeywordNamespace.Color, hx.Fg("keyword.control.import", "namespace", "keyword"))
	set(&ch.KeywordType.Color, hx.Fg("type.builtin", "type"))
	set(&ch.Operator.Color, hx.Fg("operator", "keyword.operator"))
	set(&ch.Punctuation.Color, hx.Fg("punctuation"))
	set(&ch.Name.Color, hx.Fg("variable", "ui.text"))
	set(&ch.NameBuiltin.Color, hx.Fg("function.builtin", "variable.builtin"))
	set(&ch.NameTag.Color, hx.Fg("tag"))
	set(&ch.NameAttribute.Color, hx.Fg("attribute"))
	set(&ch.NameClass.Color, hx.Fg("type"))
	ch.NameClass.Underline = nil
	set(&ch.NameConstant.Color, hx.Fg("constant"))
	set(&ch.NameDecorator.Color, hx.Fg("attribute"))
	set(&ch.NameFunction.Color, hx.Fg("function"))
	set(&ch.LiteralNumber.Color, hx.Fg("constant.numeric"))
	set(&ch.LiteralString.Color, hx.Fg("string"))
	set(&ch.LiteralStringEscape.Color, hx.Fg("constant.character.escape", "string.special"))
	set(&ch.GenericDeleted.Color, hx.Fg("diff.minus"))
	set(&ch.GenericInserted.Color, hx.Fg("diff.plus"))
	set(&ch.GenericSubheading.Color, hx.Fg("markup.heading"))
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
	opts := []glamour.TermRendererOption{glamour.WithWordWrap(width - 2), glamour.WithEmoji()}
	if m.cfg != nil {
		// Helix colors are exact hex values; keep them in code blocks too.
		opts = append(opts, glamour.WithStyles(*m.cfg), glamour.WithChromaFormatter("terminal16m"))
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
