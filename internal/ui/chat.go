package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/uuid"

	"github.com/micanis/charla/internal/complete"
	"github.com/micanis/charla/internal/config"
	"github.com/micanis/charla/internal/protocol"
	"github.com/micanis/charla/internal/timeline"
)

const (
	liveMaxLines = 12
	inputMaxRows = 8
)

// Daemon is the part of daemon.Client the chat needs.
type Daemon interface {
	Request(ctx context.Context, typ string, body any, out any) error
	Notify(ctx context.Context, typ string, body any) error
}

// Action is how the chat ended.
type Action int

const (
	ActQuit Action = iota
	ActSwitch
	ActNew
)

// Result is returned by RunChat.
type Result struct {
	Action Action
	// Target is the agent id (or prefix) for ActSwitch; empty means "pick".
	Target string
}

// ChatDeps are the inputs of the chat screen.
type ChatDeps struct {
	Daemon  Daemon
	Updates <-chan timeline.Update
	Agent   protocol.AgentSnapshot
	Config  config.Config
	Styles  Styles
	Cwd     string
}

// ---- messages ----

type (
	updateMsg        timeline.Update
	updatesClosedMsg struct{}
	commandsMsg      []protocol.Command
	filesMsg         []string
	printMsg         string
	sentMsg          struct {
		resp protocol.SendAgentMessageResponse
		err  error
	}
)
type tickMsg time.Time

// ---- live state ----

type liveText struct {
	id    string
	text  strings.Builder
	start time.Time
}

type busyPrompt struct {
	text string
}

type candKind int

const (
	candNone candKind = iota
	candSlash
	candFile
)

// Chat is the Bubble Tea model of the conversation screen.
type Chat struct {
	d      ChatDeps
	s      Styles
	md     *markdown
	input  textarea.Model
	spin   spinner.Model
	width  int
	result Result

	agent     protocol.AgentSnapshot
	connected bool
	running   bool
	turnStart time.Time

	assistant *liveText
	reasoning *liveText
	tools     map[string]*protocol.TimelineItem
	toolOrder []string
	expand    string // shown by Ctrl+O

	mine     map[string]bool
	perms    []protocol.PermissionRequest
	answered map[string]bool
	busy     *busyPrompt

	commands  []protocol.Command
	files     []string
	filesBusy bool
	cands     []complete.Candidate
	candKind  candKind
	candIdx   int

	history   []string
	histIdx   int
	quitArmed bool
	notice    string
}

// newChat builds the chat model.
func newChat(d ChatDeps) *Chat {
	ta := textarea.New()
	ta.Placeholder = "メッセージを入力（/ でコマンド、@ でファイル）"
	ta.ShowLineNumbers = false
	ta.Prompt = "› "
	ta.CharLimit = 0
	ta.SetHeight(1)
	ta.MaxHeight = inputMaxRows
	ta.FocusedStyle.CursorLine = ta.FocusedStyle.CursorLine.UnsetBackground()
	ta.FocusedStyle.Prompt = d.Styles.Accent
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("ctrl+j", "alt+enter"))
	ta.Focus()

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = d.Styles.Accent

	c := &Chat{
		d:         d,
		s:         d.Styles,
		md:        newMarkdown(d.Styles.Glamour, d.Styles.GlamourConfig, 80),
		input:     ta,
		spin:      sp,
		width:     80,
		agent:     d.Agent,
		connected: true,
		tools:     map[string]*protocol.TimelineItem{},
		mine:      map[string]bool{},
		answered:  map[string]bool{},
	}
	c.running = d.Agent.Status == protocol.StatusRunning
	for _, p := range d.Agent.PendingPermissions {
		c.addPermission(p)
	}
	return c
}

// RunChat runs the chat until the user quits, switches or starts a new agent.
func RunChat(d ChatDeps) (Result, error) {
	m, err := tea.NewProgram(newChat(d)).Run()
	if err != nil {
		return Result{}, err
	}
	return m.(*Chat).result, nil
}

func (c *Chat) Init() tea.Cmd {
	return tea.Batch(
		textarea.Blink,
		c.spin.Tick,
		c.waitUpdate(),
		c.loadCommands(),
		tick(),
		tea.Println(c.header()),
	)
}

func (c *Chat) header() string {
	a := &c.agent
	title := a.TitleText()
	if title == "" {
		title = "(無題)"
	}
	return c.s.Dim.Render(fmt.Sprintf("── %s · %s · %s · %s", a.Provider, shortID(a.ID), title, a.Cwd))
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (c *Chat) waitUpdate() tea.Cmd {
	return func() tea.Msg {
		u, ok := <-c.d.Updates
		if !ok {
			return updatesClosedMsg{}
		}
		return updateMsg(u)
	}
}

func (c *Chat) loadCommands() tea.Cmd {
	id := c.agent.ID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var r protocol.ListCommandsResponse
		if err := c.d.Daemon.Request(ctx, "list_commands_request", protocol.ListCommandsRequest{AgentID: id}, &r); err != nil {
			return commandsMsg(nil)
		}
		return commandsMsg(r.Commands)
	}
}

func (c *Chat) loadFiles() tea.Cmd {
	if c.filesBusy || c.files != nil {
		return nil
	}
	c.filesBusy = true
	cwd := c.d.Cwd
	return func() tea.Msg { return filesMsg(complete.ListFiles(cwd)) }
}

// ---- update ----

func (c *Chat) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		c.width = msg.Width
		c.input.SetWidth(max(20, msg.Width-2))
		c.md.SetWidth(min(msg.Width, 120))
		return c, nil

	case tickMsg:
		return c, tick()

	case spinner.TickMsg:
		var cmd tea.Cmd
		c.spin, cmd = c.spin.Update(msg)
		return c, cmd

	case updateMsg:
		cmd := c.onUpdate(timeline.Update(msg))
		return c, tea.Batch(cmd, c.waitUpdate())

	case updatesClosedMsg:
		c.result = Result{Action: ActQuit}
		return c, tea.Sequence(c.flushAll(), tea.Println(c.s.Error.Render("デーモンとの接続が終了しました")), tea.Quit)

	case commandsMsg:
		c.commands = msg
		c.refreshCandidates()
		return c, nil

	case filesMsg:
		c.files = msg
		c.filesBusy = false
		c.refreshCandidates()
		return c, nil

	case printMsg:
		return c, tea.Println(string(msg))

	case sentMsg:
		switch {
		case msg.err != nil:
			return c, tea.Println(c.s.Error.Render("送信できませんでした: " + msg.err.Error()))
		case !msg.resp.Accepted:
			return c, tea.Println(c.s.Error.Render("送信が受け付けられませんでした: " + derefStr(msg.resp.Error)))
		case msg.resp.DeliveryStatus == "queued":
			return c, tea.Println(c.s.Dim.Render("  (ターンが終わったら送ります)"))
		}
		return c, nil

	case tea.KeyMsg:
		return c.onKey(msg)
	}
	return c, nil
}

func (c *Chat) onKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k != "ctrl+c" {
		c.quitArmed = false
	}

	// Permission prompt takes the keyboard.
	if len(c.perms) > 0 && c.busy == nil {
		switch k {
		case "y", "Y":
			return c, c.answerPermission("yes")
		case "n", "N":
			return c, c.answerPermission("no")
		case "a", "A":
			return c, c.answerPermission("always")
		case "ctrl+c":
			return c, c.cancelTurn()
		case "ctrl+d":
			return c.quit()
		}
		return c, nil
	}

	// Interrupt / queue choice for input sent while running.
	if c.busy != nil {
		text := c.busy.text
		switch k {
		case "i", "I":
			c.busy = nil
			return c, c.send(text, protocol.BehaviorInterrupt)
		case "q", "Q", "enter":
			c.busy = nil
			return c, c.send(text, protocol.BehaviorQueue)
		case "esc", "ctrl+c":
			c.busy = nil
			c.input.SetValue(text)
			return c, nil
		}
		return c, nil
	}

	switch k {
	case "ctrl+c":
		if c.running {
			return c, c.cancelTurn()
		}
		if c.input.Value() != "" {
			c.input.Reset()
			c.refreshCandidates()
			return c, nil
		}
		if c.quitArmed {
			return c.quit()
		}
		c.quitArmed = true
		c.notice = "もう一度 Ctrl+C で終了します"
		return c, nil
	case "ctrl+d":
		if c.input.Value() == "" {
			return c.quit()
		}
	case "ctrl+o":
		if c.expand == "" {
			return c, nil
		}
		return c, tea.Println(c.s.Dim.Render(indent(c.expand, "  │ ")))
	case "esc":
		c.cands = nil
		c.candKind = candNone
		return c, nil
	case "tab":
		if len(c.cands) > 0 {
			c.applyCandidate()
			return c, nil
		}
	case "shift+tab":
		return c, c.cycleMode()
	case "up", "ctrl+p":
		if len(c.cands) > 0 {
			c.candIdx = (c.candIdx - 1 + len(c.cands)) % len(c.cands)
			return c, nil
		}
		if c.input.Line() == 0 && c.historyMove(-1) {
			return c, nil
		}
	case "down", "ctrl+n":
		if len(c.cands) > 0 {
			c.candIdx = (c.candIdx + 1) % len(c.cands)
			return c, nil
		}
		if c.input.Line() == c.input.LineCount()-1 && c.historyMove(1) {
			return c, nil
		}
	case "enter":
		if len(c.cands) > 0 && c.candidateChangesInput() {
			c.applyCandidate()
			return c, nil
		}
		v := c.input.Value()
		if strings.HasSuffix(v, "\\") {
			c.input.SetValue(strings.TrimSuffix(v, "\\") + "\n")
			c.growInput()
			return c, nil
		}
		return c, c.submit()
	}

	var cmd tea.Cmd
	c.input, cmd = c.input.Update(msg)
	c.growInput()
	cmds := []tea.Cmd{cmd}
	cmds = append(cmds, c.refreshCandidates())
	return c, tea.Batch(cmds...)
}

func (c *Chat) quit() (tea.Model, tea.Cmd) {
	c.result = Result{Action: ActQuit}
	return c, tea.Sequence(c.flushAll(), tea.Quit)
}

func (c *Chat) growInput() {
	c.input.SetHeight(min(inputMaxRows, max(1, c.input.LineCount())))
}

func (c *Chat) historyMove(delta int) bool {
	if len(c.history) == 0 {
		return false
	}
	i := c.histIdx + delta
	if i < 0 || i > len(c.history) {
		return false
	}
	c.histIdx = i
	if i == len(c.history) {
		c.input.Reset()
	} else {
		c.input.SetValue(c.history[i])
	}
	c.growInput()
	return true
}

// ---- submit ----

func (c *Chat) submit() tea.Cmd {
	raw := c.input.Value()
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	c.history = append(c.history, raw)
	c.histIdx = len(c.history)
	c.input.Reset()
	c.input.SetHeight(1)
	c.cands = nil
	c.notice = ""

	in := complete.Classify(raw)
	if in.Charla != "" {
		return c.charlaCommand(in.Charla, in.Args)
	}
	text := strings.TrimRight(in.Text, "\n ")
	if c.running {
		switch c.d.Config.BusyBehavior {
		case config.BusyInterrupt:
			return c.send(text, protocol.BehaviorInterrupt)
		case config.BusyQueue:
			return c.send(text, protocol.BehaviorQueue)
		}
		c.busy = &busyPrompt{text: text}
		return nil
	}
	return c.send(text, "")
}

func (c *Chat) send(text, behavior string) tea.Cmd {
	id := uuid.NewString()
	c.mine[id] = true
	req := protocol.SendAgentMessageRequest{AgentID: c.agent.ID, Text: text, MessageID: id, ActiveTurnBehavior: behavior}
	do := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
		defer cancel()
		var r protocol.SendAgentMessageResponse
		err := c.d.Daemon.Request(ctx, "send_agent_message_request", req, &r)
		return sentMsg{resp: r, err: err}
	}
	return tea.Sequence(c.flushAll(), tea.Println(userLine(c.s, text, false)), do)
}

func (c *Chat) cancelTurn() tea.Cmd {
	id := c.agent.ID
	c.notice = "中断しています…"
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.d.Daemon.Request(ctx, "cancel_agent_request", protocol.CancelAgentRequest{AgentID: id}, nil); err != nil {
			return printMsg(c.s.Error.Render("中断できませんでした: " + err.Error()))
		}
		return nil
	}
}

// ---- permissions ----

func (c *Chat) addPermission(p protocol.PermissionRequest) {
	if c.answered[p.ID] {
		return
	}
	for _, q := range c.perms {
		if q.ID == p.ID {
			return
		}
	}
	c.perms = append(c.perms, p)
}

func (c *Chat) answerPermission(choice string) tea.Cmd {
	p := c.perms[0]
	c.perms = c.perms[1:]
	c.answered[p.ID] = true
	resp, label := permissionChoice(p, choice)
	reply := protocol.PermissionReply{AgentID: c.agent.ID, RequestID: p.ID, Response: resp}
	do := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.d.Daemon.Notify(ctx, "agent_permission_response", reply); err != nil {
			return printMsg(c.s.Error.Render("応答を送れませんでした: " + err.Error()))
		}
		return nil
	}
	style := c.s.OK
	if resp.Behavior == "deny" {
		style = c.s.Error
	}
	return tea.Sequence(tea.Println(c.s.Dim.Render("  権限: ")+style.Render(label)), do)
}

// permissionChoice maps y / n / always to a response using the request's actions.
func permissionChoice(p protocol.PermissionRequest, choice string) (protocol.PermissionResponse, string) {
	isAlways := func(a protocol.PermissionAction) bool {
		l := strings.ToLower(a.ID + " " + a.Label)
		return strings.Contains(l, "always") || strings.Contains(l, "session") || strings.Contains(l, "don't ask") || strings.Contains(l, "remember")
	}
	var allow, always, deny *protocol.PermissionAction
	for i := range p.Actions {
		a := &p.Actions[i]
		switch {
		case a.Behavior == "deny" && deny == nil:
			deny = a
		case a.Behavior == "allow" && isAlways(*a) && always == nil:
			always = a
		case a.Behavior == "allow" && !isAlways(*a) && allow == nil:
			allow = a
		}
	}
	pick := func(behavior string, a *protocol.PermissionAction, fallback string) (protocol.PermissionResponse, string) {
		r := protocol.PermissionResponse{Behavior: behavior}
		if a != nil {
			r.SelectedActionID = a.ID
			return r, a.Label
		}
		return r, fallback
	}
	switch choice {
	case "no":
		return pick("deny", deny, "拒否")
	case "always":
		if always != nil {
			return pick("allow", always, "常に許可")
		}
		return pick("allow", allow, "許可（常に許可は使えないため今回のみ）")
	}
	return pick("allow", allow, "許可")
}

// ---- stream handling ----

func (c *Chat) onUpdate(u timeline.Update) tea.Cmd {
	switch u.Kind {
	case timeline.UpdHistory:
		if len(u.Entries) == 0 {
			return nil
		}
		var parts []string
		if u.HasOlder {
			parts = append(parts, c.s.Dim.Render(fmt.Sprintf("… これより前の履歴は省略（最新 %d 件を表示）", len(u.Entries))))
		}
		for i := range u.Entries {
			if out := renderEntry(c.s, c.md, &u.Entries[i], c.agent.Cwd); out != "" {
				parts = append(parts, out)
			}
			if it := u.Entries[i].Item; it.Type == protocol.ItemToolCall {
				c.expand = toolDetailText(&it)
			}
		}
		return tea.Println(strings.Join(parts, "\n"))
	case timeline.UpdReset:
		c.assistant, c.reasoning = nil, nil
		c.tools, c.toolOrder = map[string]*protocol.TimelineItem{}, nil
		return tea.Println(c.s.Dim.Render("── 履歴を読み込み直しました ──"))
	case timeline.UpdAgent:
		c.agent = *u.Agent
		c.running = u.Agent.Status == protocol.StatusRunning
		for _, p := range u.Agent.PendingPermissions {
			c.addPermission(p)
		}
		return nil
	case timeline.UpdConn:
		c.connected = u.Connected
		return nil
	case timeline.UpdError:
		return tea.Println(c.s.Error.Render("同期エラー: " + u.Err.Error()))
	case timeline.UpdEvent:
		return c.onEvent(u.Event)
	}
	return nil
}

func (c *Chat) onEvent(ev protocol.StreamEvent) tea.Cmd {
	switch ev.Type {
	case protocol.EventTurnStarted:
		c.running = true
		c.turnStart = time.Now()
		return nil
	case protocol.EventTurnCompleted:
		c.running = false
		c.notice = ""
		if ev.Usage != nil {
			c.agent.LastUsage = ev.Usage
		}
		return c.flushAll()
	case protocol.EventTurnFailed:
		c.running = false
		return tea.Sequence(c.flushAll(), tea.Println(c.s.Error.Render("✗ ターンが失敗しました: "+ev.Error)))
	case protocol.EventTurnCanceled:
		c.running = false
		c.notice = ""
		return tea.Sequence(c.flushAll(), tea.Println(c.s.Dim.Render("  (中断しました)")))
	case protocol.EventPermissionRequested:
		if ev.Request != nil {
			c.addPermission(*ev.Request)
		}
		return c.flushText()
	case protocol.EventPermissionResolved:
		for i, p := range c.perms {
			if p.ID == ev.RequestID {
				c.perms = slices.Delete(c.perms, i, i+1)
				c.answered[p.ID] = true
				return tea.Println(c.s.Dim.Render("  権限: 他の端末で応答されました"))
			}
		}
		return nil
	case protocol.EventTimeline:
		if ev.Item != nil {
			return c.onItem(ev.Item)
		}
	}
	return nil
}

func (c *Chat) onItem(it *protocol.TimelineItem) tea.Cmd {
	switch it.Type {
	case protocol.ItemUserMessage:
		if c.mine[it.ClientMessageID] || c.mine[it.MessageID] {
			return nil
		}
		return tea.Sequence(c.flushAll(), tea.Println(userLine(c.s, it.Text, true)))
	case protocol.ItemAssistantMessage:
		var cmd tea.Cmd
		if c.reasoning != nil {
			cmd = c.flushReasoning()
		}
		if c.assistant != nil && it.MessageID != "" && c.assistant.id != it.MessageID {
			cmd = tea.Sequence(cmd, c.flushAssistant())
		}
		if c.assistant == nil {
			c.assistant = &liveText{id: it.MessageID, start: time.Now()}
		}
		c.assistant.text.WriteString(it.Text)
		return cmd
	case protocol.ItemReasoning:
		var cmd tea.Cmd
		if c.assistant != nil {
			cmd = c.flushAssistant()
		}
		if c.reasoning == nil {
			c.reasoning = &liveText{start: time.Now()}
		}
		c.reasoning.text.WriteString(it.Text)
		return cmd
	case protocol.ItemToolCall:
		cmd := c.flushText()
		item := *it
		if _, ok := c.tools[it.CallID]; !ok {
			c.toolOrder = append(c.toolOrder, it.CallID)
		}
		c.tools[it.CallID] = &item
		if it.Status == "running" {
			return cmd
		}
		delete(c.tools, it.CallID)
		c.toolOrder = slices.DeleteFunc(c.toolOrder, func(id string) bool { return id == it.CallID })
		c.expand = toolDetailText(&item)
		return tea.Sequence(cmd, tea.Println(toolLine(c.s, &item, c.agent.Cwd)))
	case protocol.ItemTodo:
		return tea.Sequence(c.flushText(), tea.Println(todoLines(c.s, it.Items)))
	default:
		if line := miscLine(c.s, it); line != "" {
			return tea.Sequence(c.flushText(), tea.Println(line))
		}
	}
	return nil
}

func (c *Chat) flushText() tea.Cmd {
	return tea.Sequence(c.flushReasoning(), c.flushAssistant())
}

// flushAll prints everything live, including unfinished tool calls.
func (c *Chat) flushAll() tea.Cmd {
	cmds := []tea.Cmd{c.flushText()}
	for _, id := range c.toolOrder {
		if it := c.tools[id]; it != nil {
			cmds = append(cmds, tea.Println(toolLine(c.s, it, c.agent.Cwd)))
		}
	}
	c.tools, c.toolOrder = map[string]*protocol.TimelineItem{}, nil
	return tea.Sequence(cmds...)
}

func (c *Chat) flushAssistant() tea.Cmd {
	a := c.assistant
	c.assistant = nil
	if a == nil || strings.TrimSpace(a.text.String()) == "" {
		return nil
	}
	return tea.Println(c.md.Render(a.text.String()))
}

func (c *Chat) flushReasoning() tea.Cmd {
	r := c.reasoning
	c.reasoning = nil
	if r == nil {
		return nil
	}
	c.expand = strings.TrimSpace(r.text.String())
	return tea.Println(thoughtLine(c.s, time.Since(r.start)))
}

// ---- completion ----

func (c *Chat) refreshCandidates() tea.Cmd {
	v := c.input.Value()
	prev := c.candKind
	c.cands, c.candKind = nil, candNone
	if cands, ok := complete.Slash(v, c.commands); ok {
		c.cands, c.candKind = cands, candSlash
	} else if tok, ok := complete.AtToken(v); ok {
		if c.files == nil {
			return c.loadFiles()
		}
		c.cands, c.candKind = complete.Files(tok, c.files), candFile
	}
	if c.candKind != prev || c.candIdx >= len(c.cands) {
		c.candIdx = 0
	}
	return nil
}

func (c *Chat) candidateChangesInput() bool {
	v := c.input.Value()
	cand := c.cands[c.candIdx]
	switch c.candKind {
	case candSlash:
		return v != cand.Replace
	case candFile:
		tok, _ := complete.AtToken(v)
		return tok != cand.Replace
	}
	return false
}

func (c *Chat) applyCandidate() {
	v := c.input.Value()
	cand := c.cands[c.candIdx]
	switch c.candKind {
	case candSlash:
		v = cand.Replace + " "
	case candFile:
		tok, _ := complete.AtToken(v)
		v = strings.TrimSuffix(v, tok) + cand.Replace + " "
	}
	c.input.SetValue(v)
	c.input.CursorEnd()
	c.cands, c.candKind = nil, candNone
}

// ---- view ----

func (c *Chat) View() string {
	var b strings.Builder

	if c.reasoning != nil {
		b.WriteString(c.spin.View() + c.s.Dim.Render(" 考えています… "+formatDuration(time.Since(c.reasoning.start))) + "\n")
	}
	if c.assistant != nil {
		b.WriteString(tailLines(wrapPlain(c.assistant.text.String(), c.width), liveMaxLines) + "\n")
	}
	for _, id := range c.toolOrder {
		if it := c.tools[id]; it != nil {
			name, arg := toolTitle(it, c.agent.Cwd)
			b.WriteString(c.spin.View() + " " + c.s.Bold.Render(name) + "  " + c.s.Dim.Render(arg) + "\n")
		}
	}

	switch {
	case len(c.perms) > 0 && c.busy == nil:
		b.WriteString(c.permissionView() + "\n")
	case c.busy != nil:
		b.WriteString(c.s.Prompt.Render("実行中です。どうしますか?  "+
			c.s.Bold.Render("[i]")+" 割り込む / "+c.s.Bold.Render("[q]")+" 終わったら送る（Enter）/ Esc 取り消し") + "\n")
	default:
		b.WriteString(c.s.Box.Width(max(20, c.width-2)).Render(c.input.View()) + "\n")
		if len(c.cands) > 0 {
			b.WriteString(c.candidatesView())
		}
	}
	b.WriteString(c.statusLine())
	return b.String()
}

func (c *Chat) permissionView() string {
	p := c.perms[0]
	title := p.Title
	if title == "" {
		title = p.Name
	}
	var body []string
	body = append(body, c.s.Warn.Render("⚠ 権限の確認")+"  "+c.s.Bold.Render(title))
	if p.Detail != nil {
		item := protocol.TimelineItem{Name: p.Name, Detail: p.Detail}
		name, arg := toolTitle(&item, c.agent.Cwd)
		body = append(body, "  "+name+"  "+c.s.Dim.Render(arg))
	}
	if p.Description != "" {
		body = append(body, "  "+c.s.Dim.Render(truncate(p.Description, 200)))
	}
	body = append(body, "許可しますか? "+c.s.Bold.Render("[y]")+"es / "+c.s.Bold.Render("[n]")+"o / "+c.s.Bold.Render("[a]")+"lways")
	if len(c.perms) > 1 {
		body = append(body, c.s.Dim.Render(fmt.Sprintf("（ほか %d 件）", len(c.perms)-1)))
	}
	return c.s.Prompt.Render(strings.Join(body, "\n"))
}

func (c *Chat) candidatesView() string {
	var b strings.Builder
	for i, cand := range c.cands {
		label := cand.Label
		if cand.Hint != "" {
			label += " " + cand.Hint
		}
		mark := "  "
		switch cand.Source {
		case complete.FromSkill:
			mark = "◆ "
		case complete.FromCharla:
			mark = "› "
		}
		line := mark + label
		if cand.Description != "" {
			line += "  " + c.s.Dim.Render(truncate(cand.Description, max(10, c.width-len([]rune(label))-10)))
		}
		if i == c.candIdx {
			line = c.s.Select.Render(mark+label) + strings.TrimPrefix(line, mark+label)
		}
		b.WriteString(c.s.Popup.Render(line) + "\n")
	}
	return b.String()
}

func (c *Chat) statusLine() string {
	a := &c.agent
	parts := []string{a.Provider}
	if m := a.ModelName(); m != "" {
		parts = append(parts, m)
	}
	if m := a.ModeLabel(); m != "" {
		parts = append(parts, m)
	}
	state := "待機中"
	switch {
	case len(c.perms) > 0:
		state = c.s.Warn.Render("権限の確認待ち")
	case c.running:
		state = c.s.Accent.Render("実行中")
		if !c.turnStart.IsZero() {
			state += " " + formatDuration(time.Since(c.turnStart))
		}
	case a.Status == protocol.StatusError:
		state = c.s.Error.Render("エラー")
	case a.Status == protocol.StatusClosed:
		state = "停止中（送ると再開）"
	}
	parts = append(parts, state)
	if u := a.LastUsage; u != nil && u.ContextWindowUsedTokens != nil && u.ContextWindowMaxTokens != nil && *u.ContextWindowMaxTokens > 0 {
		parts = append(parts, fmt.Sprintf("ctx %d%%", *u.ContextWindowUsedTokens*100 / *u.ContextWindowMaxTokens))
	}
	if c.connected {
		parts = append(parts, c.s.OK.Render("●")+c.s.Status.Render(" 接続中"))
	} else {
		parts = append(parts, c.s.Error.Render("● 再接続中…"))
	}
	line := c.s.Status.Render(" " + strings.Join(parts, c.s.Status.Render(" · ")))
	if c.notice != "" {
		line += "  " + c.s.Warn.Render(c.notice)
	}
	return line
}

// ---- helpers ----

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func wrapPlain(s string, width int) string {
	if width <= 4 {
		return s
	}
	return ansi.Hardwrap(s, width-2, true)
}
