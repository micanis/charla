# charla 草案

作成日：2026-12-03 ／ 状態：草案

Paseo のエージェントと、ターミナルから codex / claude と同じ感覚で会話するための CLI。会話はスマホアプリとリアルタイムで同期する。Go 製のシングルバイナリとして配布する。

## 背景

- Paseo のスマホアプリは会話形式で使えるが、PC 側の `paseo` CLI は `send` / `attach` / `logs` に分かれていて会話形式で使えない。
- PC のターミナルで `codex` / `claude` を直接起動すると Paseo とは別のセッションになり、スマホと同期しない。
- 「Import session」は読み込んだ時点の写しを作るだけなので、その後は会話が2本に分かれる。Codex のセッションは import 自体も失敗する（Paseo 0.18.2 / codex-cli 0.164.0）。
- GUI（Paseo Desktop）、Docker の Web UI、tmux / Zellij での画面共有は使わない。

## 名前

**charla**（スペイン語で「おしゃべり」）。Paseo（「散歩」）に合わせてスペイン語から選んだ。コマンド名とバイナリ名は同じ（例：`charla codex`）。

2026-12-03 時点で Homebrew・nixpkgs に同名のパッケージはなく、GitHub の同名リポジトリは小規模で無関係なものだけ。

## 要件

1. エージェントと同じように入力を待つ（会話形式）
2. 結果をスタイル付きで表示する
3. `charla codex` / `charla claude` で起動する。オプションは各エージェントに合わせる
4. 各エージェントのスラッシュコマンドを使える
5. 入力中に候補を表示する
6. スマホとの同期を即時に行う
7. Go だけで書き、シングルバイナリとして配布する

## 方針：デーモンと WebSocket で直接話す

`paseo` CLI を呼び出す方式は採らない。CLI にはスラッシュコマンド一覧の取得、権限確認への応答、イベントの購読がないため。

スマホアプリやデスクトップアプリと同じく、デーモン（既定 `127.0.0.1:6767`）に WebSocket で接続する。Paseo 0.18.2 の `packages/protocol/dist/messages.js` で確認したメッセージは次のとおり。

| 用途 | メッセージ |
|---|---|
| 接続・認証 | `hello`（ローカルでは `$PASEO_HOME/local-credential` を `{kind: "localCredential", token}` として送る）／`hello.rejected` |
| エージェント一覧（購読） | `fetch_agents_request`（`subscribe` あり）→ `fetch_agents_response`, `agent_update` |
| 作成 / 再開 | `create_agent_request` / `resume_agent_request` |
| 送信 | `send_agent_message_request` → `send_agent_message_response` |
| 中断 | `cancel_agent_request` |
| ストリーム | `agent_stream`（`seq` と `epoch` 付き。`user_message` も届く） |
| 状態 | `agent_status` |
| 履歴 | `fetch_agent_timeline_request` |
| コマンド候補 | `list_commands_request` → `list_commands_response`（`name`, `description`, `argumentHint`, `kind: command\|skill`） |
| 権限 | `agent_permission_request` → `agent_permission_response`、`agent_permission_resolved` |
| 設定変更 | `set_agent_model_request` / `set_agent_mode_request` / `set_agent_thinking_request` |

### リスク

- この通信形式は公式には公開されていない。Paseo の更新で壊れる可能性がある。
  - 使うメッセージだけを Go の型に起こし、知らないフィールドやメッセージは無視する。
  - 対応を確認した Paseo のバージョン範囲をバイナリに埋め込み、`hello` で分かるデーモンのバージョンが範囲外なら警告する。
  - 実際のデーモンを相手にする互換テストを用意し、Paseo の新しいリリースで CI を回す。
- 配布するので、Paseo のライセンスとの関係を確認する。Paseo のコードは取り込まず、通信形式だけに合わせて独自に実装する。上流には「公式の CLI チャットモード」や「プロトコルの公開」の要望をあわせて出しておく。

## 起動の仕方

各エージェントの書き方に合わせる。再開の対象は Paseo のエージェントなので、スマホで始めた会話も一覧に出る。

| | 本家 | charla |
|---|---|---|
| Codex 新規 | `codex` | `charla codex` |
| Codex 一覧から選んで再開 | `codex resume` | `charla codex resume` |
| Codex 前回の続き | `codex resume --last` | `charla codex resume --last` |
| Codex ID 指定 | `codex resume <id>` | `charla codex resume <id>` |
| Claude 新規 | `claude` | `charla claude` |
| Claude 前回の続き | `claude -c` / `--continue` | `charla claude -c` |
| Claude 一覧から選んで再開 | `claude -r` / `--resume` | `charla claude -r` |
| Claude ID 指定 | `claude -r <id>` | `charla claude -r <id>` |
| 全エージェントから選ぶ | — | `charla` |

- `-m` / `--model` などよく使うオプションは各エージェントと同じ名前にする。
- 一覧は今いるフォルダのものを優先して表示する。ID は先頭数文字でよい。
- 他のプロバイダ（opencode など）は `paseo provider ls` で使えるものを同じ仕組みで扱う。書き方の対応表はプロバイダごとに持つ。
- 共通オプション：`--host <host:port>`（接続先）、`--home <path>`（`PASEO_HOME`）。

## 画面と操作

Bubble Tea を全画面ではなくインライン表示で使う。codex / claude と同じく、下に入力欄、上に会話が流れる。

- **入力**：Enter で送信、Shift+Enter（または `\` + Enter）で改行。Ctrl+C で実行中のターンを中断し、待機中なら終了確認を出す。Ctrl+D で終了。↑↓ で入力履歴。Shift+Tab でモードを順に切り替える（Claude Code と同じ）。
- **返答**：Markdown を glamour で整形する。
- **ツール実行**：`● Shell  pnpm build` のように薄い色の1行にまとめる。展開して詳細を見られるようにする。
- **思考**：折りたたみ、スピナーと経過時間を出す。
- **権限確認**：`許可しますか? [y]es / [n]o / [a]lways`。
- **ステータス行**：プロバイダ / モデル / モード / 状態 / 接続状態。
- **テーマ**：lipgloss のスタイルを設定ファイルで変えられるようにする。ターミナルの明暗を自動で判定する。

## コマンドと候補

- `/` で始まる入力はエージェントにそのまま送る（`/compact`、`/review` など）。
- charla 自身のコマンド：`/exit` `/new` `/switch` `/agents` `/model` `/mode`。名前がかぶったら charla を優先し、`//name` と打てばエージェントに送る。
- `/` を打つと、`list_commands_request` で取ったコマンドと charla のコマンドを説明付きで出す。skill は印を付けて区別する。
- `@` を打つと、今のフォルダのファイルを絞り込み検索で出す（`.gitignore` を考慮）。
- Tab で補完、↑↓ で候補を選ぶ。

## スマホとの即時同期

| 仕組み | 使うもの |
|---|---|
| 会話の流れ | `agent_stream`（返答・ツール・`user_message`） |
| 状態の変化 | `agent_status` / `agent_update` |
| 一覧の変化 | `fetch_agents_request` の購読 |
| 抜けの検出 | 各イベントの `seq` / `epoch` |

- スマホから送った指示はすぐ PC に表示する。送信元の端末が分かれば `📱 you>` と表示し、分からなければ `you>` にする（要調査）。
- スマホで始まったターンの返答も PC にストリーミングで流す。
- スマホで権限確認に答えたら、PC の y/n 入力欄は自動で閉じる（`agent_permission_resolved`）。
- 実行中に PC で入力したら「割り込む / 終わったら送る」を選べる（`interrupt` / `queue`）。初期値は設定で変えられる。
- 起動時は履歴を表示してから購読を始め、`seq` がつながっているか確認する。
- `seq` が飛んだり `epoch` が変わったりしたら、抜けた部分を取り直す。
- 切断時は自動で再接続し、最後の `seq` の続きから取り直す。スリープ復帰時も同じ。

## 接続先

| 段階 | 接続先 | 認証 |
|---|---|---|
| v0.1 | 同じマシンのデーモン（`127.0.0.1:6767`） | `local-credential` |
| v0.2 | LAN / Tailscale の direct 接続（`--host`） | パスワード / bearer（要調査） |
| 後回し | relay 経由（`relay.paseo.sh`） | E2EE の実装が必要。上流の仕様が固まってから検討 |

## 構成

```
charla/
  cmd/charla/main.go     # 引数解析、プロバイダごとの書き方の対応
  internal/daemon/       # WebSocket 接続、hello、requestId の対応付け、再接続
  internal/protocol/     # 使うメッセージの型。対応 Paseo バージョンを記録
  internal/agents/       # エージェントの一覧・取得・作成
  internal/timeline/     # 履歴取得、購読、seq / epoch による抜けの検出
  internal/ui/           # Bubble Tea：入力欄、候補、表示、権限確認、ステータス行
  internal/complete/     # / と @ の候補
  internal/config/       # 設定ファイル（$XDG_CONFIG_HOME/charla/config.toml）
  testdata/              # 記録したデーモンとのやり取り（テスト用）
```

使うライブラリ：`github.com/coder/websocket`、`github.com/charmbracelet/bubbletea`、`bubbles`、`lipgloss`、`glamour`。すべて Go。

## 配布

- GoReleaser で macOS（arm64 / amd64）と Linux（arm64 / amd64）のバイナリと `.deb` を作り、GitHub Releases に置く（`.goreleaser.yaml`、`v*` タグで `release.yml`）。
- macOS のバイナリは Developer ID で署名し、公証する（GoReleaser の `notarize.macos`、Linux 上で動く）。
- Homebrew は `micanis/homebrew-tap` に Cask を置く。
- apt はリポジトリを持たず、Releases の `.deb` を `apt install ./…deb` で入れてもらう。
- Nix flake（`buildGoModule`）を用意する。dotfiles からは flake を参照する。CI で `nix build` して vendorHash のずれを検出する。
- `--version` で、自分のバージョンと対応する Paseo のバージョン範囲を表示する。

## 進める順番

1. **接続と同期の土台**：hello、履歴の表示、購読、`charla <id>` で1往復。スマホとの即時同期まで動かす（表示はただのテキスト）。
2. **表示**：ストリーミング、Markdown、ツール表示、ステータス行。
3. **起動の仕方**：`charla codex` / `claude` と resume 系。
4. **コマンド**：`/` の候補と送信、charla のコマンド。
5. **仕上げ**：権限確認、`@` のファイル候補、再接続の作り込み。
6. **配布**：GoReleaser、Homebrew tap、Nix flake、互換テストの CI。
7. **接続先の拡張**：`--host` での direct 接続。

## 調べること

- [ ] `hello` のメッセージ全体と、返ってくるデーモン情報（バージョン、機能）
- [ ] `user_message` に送信元クライアントの情報が含まれるか
- [ ] スラッシュコマンドをエージェントに送るときの形式（ただのテキストか、専用のフィールドがあるか）
- [ ] `resume_agent_request` が閉じた（`closed`）エージェントで何をするか
- [ ] direct 接続の認証方式
- [ ] Paseo のライセンス（README の表記と LICENSE ファイルが違うという情報がある）
