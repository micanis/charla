// Command charla chats with Paseo agents from the terminal, in sync with
// the Paseo mobile app.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/micanis/charla/internal/agents"
	"github.com/micanis/charla/internal/config"
	"github.com/micanis/charla/internal/daemon"
	"github.com/micanis/charla/internal/helix"
	"github.com/micanis/charla/internal/protocol"
	"github.com/micanis/charla/internal/timeline"
	"github.com/micanis/charla/internal/ui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, ui.ErrCanceled) {
			os.Exit(130)
		}
		fmt.Fprintln(os.Stderr, "charla:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	// Flags that need no daemon. Provider names are unknown yet, so treat
	// every word as one; only Help / Version / Host / Home are used here.
	pre, _ := parseArgs(args, func(string) bool { return true })
	if pre.Help {
		fmt.Print(usage)
		return nil
	}
	if pre.Version {
		fmt.Printf("charla %s (Paseo >= %s, < %s)\n", version, protocol.MinPaseo, protocol.MaxPaseoExclusive)
		return nil
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		return err
	}
	home := pre.Home
	if home == "" {
		home = daemon.PaseoHome()
	}
	host := daemon.ResolveHost(pre.Host, home)

	client, err := connect(host, home)
	if err != nil {
		return err
	}
	defer client.Close()

	if v := client.ServerInfo().Version; !protocol.VersionSupported(v) {
		fmt.Fprintf(os.Stderr, "charla: 警告: Paseo %s は動作確認済みの範囲（>= %s, < %s）外です\n", v, protocol.MinPaseo, protocol.MaxPaseoExclusive)
	}

	providers, err := availableProviders(client)
	if err != nil {
		return err
	}
	launch, err := parseArgs(args, func(s string) bool { _, ok := providers[s]; return ok })
	if err != nil {
		return fmt.Errorf("%w\n\n%s", err, usage)
	}
	if launch.Provider != "" && !providers[launch.Provider] {
		return fmt.Errorf("プロバイダ %s は今使えません（paseo provider ls で確認してください）", launch.Provider)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	dark := lipgloss.HasDarkBackground()
	styles := ui.NewStyles(dark, cfg.Theme, cfg.Glamour, helixTheme(cfg.HelixTheme, dark))

	agent, err := resolve(client, styles, launch, cwd)
	if err != nil {
		return err
	}
	for {
		res, err := chat(client, cfg, styles, agent, cwd)
		if err != nil {
			return err
		}
		switch res.Action {
		case ui.ActQuit:
			return nil
		case ui.ActNew:
			agent, err = agents.Create(context.Background(), client, agent.Provider, cwd, "")
		case ui.ActSwitch:
			if res.Target == "" {
				agent, err = pick(client, styles, "", "切り替えるエージェント", cwd)
			} else {
				agent, err = agents.Get(context.Background(), client, res.Target)
			}
		}
		if errors.Is(err, ui.ErrCanceled) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// helixTheme loads the Helix theme to borrow colors from; nil when there is
// none. Problems are only reported for a theme named in charla's config:
// the one from Helix's config may be built in and not on disk.
func helixTheme(name string, dark bool) *helix.Theme {
	if name == "off" {
		return nil
	}
	explicit := name != ""
	if !explicit {
		n, err := helix.ConfiguredTheme(dark)
		if err != nil {
			return nil
		}
		name = n
	}
	t, err := helix.Load(name)
	if err != nil && explicit {
		fmt.Fprintln(os.Stderr, "charla: 警告:", err)
	}
	return t
}

func connect(host, home string) (*daemon.Client, error) {
	var token string
	if daemon.IsLocalHost(host) {
		t, err := daemon.LocalCredential(home)
		if err != nil {
			return nil, fmt.Errorf("Paseo のローカル認証情報を読めません（%s）。デーモンは起動していますか？: %w", home, err)
		}
		token = t
	}
	clientID, err := daemon.ClientID()
	if err != nil {
		return nil, err
	}
	var trace io.Writer
	if p := os.Getenv("CHARLA_TRACE"); p != "" {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, err
		}
		trace = f
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := daemon.Dial(ctx, daemon.Options{
		URL: daemon.WSURL(host), ClientID: clientID, Token: token, AppVersion: "charla/" + version, Trace: trace,
	})
	if err != nil {
		return nil, fmt.Errorf("Paseo デーモン（%s）に接続できません: %w", host, err)
	}
	return c, nil
}

// availableProviders maps every provider name to whether it is usable now.
func availableProviders(c *daemon.Client) (map[string]bool, error) {
	var r protocol.ListProvidersResponse
	if err := c.Request(context.Background(), "list_available_providers_request", struct{}{}, &r); err != nil {
		return nil, fmt.Errorf("プロバイダ一覧を取得できません: %w", err)
	}
	out := map[string]bool{}
	for _, p := range r.Providers {
		out[p.Provider] = p.Available
	}
	return out, nil
}

func resolve(c *daemon.Client, s ui.Styles, l Launch, cwd string) (protocol.AgentSnapshot, error) {
	var (
		agent protocol.AgentSnapshot
		err   error
	)
	switch l.Mode {
	case ModeNew:
		return agents.Create(context.Background(), c, l.Provider, cwd, l.Model)
	case ModePickAll:
		agent, err = pick(c, s, "", "開くエージェント", cwd)
	case ModePick:
		agent, err = pick(c, s, l.Provider, l.Provider+" のエージェント", cwd)
	case ModeLast:
		agent, err = agents.Latest(context.Background(), c, l.Provider, cwd)
	case ModeID:
		agent, err = agents.Get(context.Background(), c, l.ID)
		if err == nil && l.Provider != "" && agent.Provider != l.Provider {
			err = fmt.Errorf("%s は %s のエージェントです", l.ID, agent.Provider)
		}
	}
	if err != nil {
		return agent, err
	}
	if l.Model != "" && l.Model != agent.ModelName() {
		var r protocol.SetResponse
		if err := c.Request(context.Background(), "set_agent_model_request", protocol.SetModelRequest{AgentID: agent.ID, ModelID: &l.Model}, &r); err != nil {
			return agent, fmt.Errorf("モデルを変更できません: %w", err)
		}
	}
	return agent, nil
}

func pick(c *daemon.Client, s ui.Styles, provider, title, cwd string) (protocol.AgentSnapshot, error) {
	list, err := agents.List(context.Background(), c, provider)
	if err != nil {
		return protocol.AgentSnapshot{}, err
	}
	agents.Sort(list, cwd)
	a, err := ui.PickAgent(s, title, cwd, list)
	if err != nil {
		return protocol.AgentSnapshot{}, err
	}
	return *a, nil
}

func chat(c *daemon.Client, cfg config.Config, s ui.Styles, agent protocol.AgentSnapshot, cwd string) (ui.Result, error) {
	ctx, cancel := context.WithCancel(context.Background())
	updates := make(chan timeline.Update, 256)
	sess := timeline.NewSession(c, c.Events(), agent.ID, updates)
	errc := make(chan error, 1)
	go func() {
		err := sess.Run(ctx)
		close(updates)
		errc <- err
	}()

	res, err := ui.RunChat(ui.ChatDeps{Daemon: c, Updates: updates, Agent: agent, Config: cfg, Styles: s, Cwd: cwd})
	cancel()
	if serr := <-errc; err == nil && serr != nil && !errors.Is(serr, context.Canceled) {
		err = fmt.Errorf("同期を続けられません: %w", serr)
	}
	return res, err
}
