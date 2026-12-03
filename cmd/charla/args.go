package main

import (
	"fmt"
	"strings"
)

// Mode is what charla should open.
type Mode int

const (
	// ModePickAll: choose from every agent (bare `charla`).
	ModePickAll Mode = iota
	// ModeNew: start a new agent of Provider.
	ModeNew
	// ModePick: choose from Provider's agents.
	ModePick
	// ModeLast: reopen the most recent agent of Provider in this folder.
	ModeLast
	// ModeID: open the agent ID (a prefix is fine).
	ModeID
)

// Launch is the parsed command line.
type Launch struct {
	Provider string
	Mode     Mode
	ID       string
	Model    string
	Host     string
	Home     string
	Version  bool
	Help     bool
}

const usage = `charla - Paseo のエージェントとターミナルで会話する

使い方:
  charla                          全エージェントから選んで開く
  charla <id>                     エージェントを ID（先頭数文字でよい）で開く
  charla claude [-c | -r [id]]    Claude: 新規 / 前回の続き / 一覧から選ぶ / ID 指定
  charla codex [resume [--last | id]]
                                  Codex: 新規 / 一覧から選ぶ / 前回の続き / ID 指定
  charla <provider> ...           その他のプロバイダは codex と同じ書き方

オプション:
  -m, --model <model>   モデル（新規作成時。再開時は切り替え）
      --host <host:port> 接続先のデーモン（既定 127.0.0.1:6767）
      --home <path>     PASEO_HOME（既定 ~/.paseo）
  -V, --version         バージョンを表示
  -h, --help            このヘルプを表示

入力中:
  Enter 送信 / Ctrl+J・Alt+Enter・行末の \ で改行 / ↑↓ 履歴 / Tab 補完
  Ctrl+C 実行中のターンを中断（待機中は2回で終了）/ Ctrl+D 終了 / Ctrl+O 直前の詳細
`

// claudeStyle reports whether a provider takes claude's flags (-c / -r)
// instead of codex's resume subcommand.
func claudeStyle(provider string) bool { return provider == "claude" }

// parseArgs parses the command line. isProvider tells provider names from agent ids.
func parseArgs(args []string, isProvider func(string) bool) (Launch, error) {
	var l Launch
	var pos []string
	var resumeFlag, continueFlag, lastFlag bool
	resumeID := ""

	value := func(i *int, name string) (string, error) {
		a := args[*i]
		if eq := strings.IndexByte(a, '='); eq >= 0 && strings.HasPrefix(a, "--") {
			return a[eq+1:], nil
		}
		if *i+1 >= len(args) {
			return "", fmt.Errorf("%s には値が必要です", name)
		}
		*i++
		return args[*i], nil
	}

	for i := 0; i < len(args); i++ {
		a := args[i]
		name := a
		if eq := strings.IndexByte(a, '='); eq >= 0 && strings.HasPrefix(a, "--") {
			name = a[:eq]
		}
		var err error
		switch name {
		case "-h", "--help":
			l.Help = true
		case "-V", "--version":
			l.Version = true
		case "-m", "--model":
			l.Model, err = value(&i, name)
		case "--host":
			l.Host, err = value(&i, name)
		case "--home":
			l.Home, err = value(&i, name)
		case "-c", "--continue":
			continueFlag = true
		case "-r", "--resume":
			resumeFlag = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				resumeID = args[i]
			}
		case "--last":
			lastFlag = true
		default:
			if strings.HasPrefix(a, "-") {
				return l, fmt.Errorf("不明なオプションです: %s", a)
			}
			pos = append(pos, a)
		}
		if err != nil {
			return l, err
		}
	}
	if l.Help || l.Version {
		return l, nil
	}

	if len(pos) == 0 {
		if continueFlag || resumeFlag || lastFlag {
			return l, fmt.Errorf("プロバイダを指定してください（例: charla claude -c）")
		}
		l.Mode = ModePickAll
		return l, nil
	}

	if !isProvider(pos[0]) {
		if len(pos) > 1 || continueFlag || resumeFlag || lastFlag {
			return l, fmt.Errorf("不明なプロバイダです: %s", pos[0])
		}
		l.Mode, l.ID = ModeID, pos[0]
		return l, nil
	}
	l.Provider = pos[0]
	rest := pos[1:]

	if claudeStyle(l.Provider) {
		if len(rest) > 0 {
			return l, fmt.Errorf("%s: 余分な引数です: %s", l.Provider, strings.Join(rest, " "))
		}
		if lastFlag {
			return l, fmt.Errorf("%s では --last の代わりに -c を使ってください", l.Provider)
		}
		switch {
		case continueFlag && resumeFlag:
			return l, fmt.Errorf("-c と -r は同時に使えません")
		case continueFlag:
			l.Mode = ModeLast
		case resumeFlag && resumeID != "":
			l.Mode, l.ID = ModeID, resumeID
		case resumeFlag:
			l.Mode = ModePick
		default:
			l.Mode = ModeNew
		}
		return l, nil
	}

	// codex style
	if continueFlag || resumeFlag {
		return l, fmt.Errorf("%s では resume [--last | <id>] を使ってください", l.Provider)
	}
	if len(rest) == 0 {
		if lastFlag {
			return l, fmt.Errorf("--last は resume と一緒に使ってください（例: charla %s resume --last）", l.Provider)
		}
		l.Mode = ModeNew
		return l, nil
	}
	if rest[0] != "resume" {
		return l, fmt.Errorf("%s: 不明なサブコマンドです: %s", l.Provider, rest[0])
	}
	switch {
	case len(rest) > 2:
		return l, fmt.Errorf("%s resume: 余分な引数です", l.Provider)
	case lastFlag && len(rest) == 2:
		return l, fmt.Errorf("--last と ID は同時に使えません")
	case lastFlag:
		l.Mode = ModeLast
	case len(rest) == 2:
		l.Mode, l.ID = ModeID, rest[1]
	default:
		l.Mode = ModePick
	}
	return l, nil
}
