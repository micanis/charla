# charla

Paseo のエージェントと、ターミナルから codex / claude と同じ感覚で会話する CLI。設計は [DRAFT.md](DRAFT.md)。

## インストール

```sh
brew install --cask micanis/tap/charla       # Homebrew（macOS / Linux）
nix profile install github:micanis/charla    # Nix（flake）
```

Debian / Ubuntu は [Releases](https://github.com/micanis/charla/releases) の `.deb` を `sudo apt install ./charla_*.deb` で入れる。そのほかは同じ場所の `tar.gz` を展開して `charla` を PATH に置く。

## リリース

`v*` のタグを push すると GitHub Actions が GoReleaser を動かし、バイナリ・`.deb`・Homebrew の Cask を公開する。手元での試しビルドは `devbox run -- goreleaser release --snapshot --clean`。

## ローカルで動かす

```sh
devbox shell                     # Go の開発環境（direnv があれば cd で自動）
go build -o charla ./cmd/charla
./charla claude                  # 今のフォルダで Claude の新規エージェント
./charla claude -c               # 前回の続き（-r で一覧から選ぶ）
./charla codex resume --last     # Codex の前回の続き
./charla                         # 全エージェントから選ぶ
```

Paseo デーモン（既定 `127.0.0.1:6767`）が同じマシンで動いている必要がある。

## テスト

```sh
golangci-lint run ./...                                    # lint（設定は .golangci.yml）
go test ./...                                              # 単体テスト（デーモン不要）
go test -tags integration -run Handshake ./internal/daemon/   # 実デーモンとの互換テスト（エージェントは作らない）
```

実デーモンとのやり取りを記録し直すときは次のようにする（使い捨てのエージェントを1つ作り、1ターン実行してからアーカイブする）。

```sh
CHARLA_PROBE_DIR=/tmp/probe CHARLA_PROBE_OUT=$PWD/testdata/claude_turn.jsonl \
  go test -tags integration -run Probe ./internal/daemon/
```

`CHARLA_TRACE=/path/to/file.jsonl ./charla ...` とすると、送受信した全フレームを JSONL で記録する。

## 設定

`$XDG_CONFIG_HOME/charla/config.toml`（なくてもよい）

```toml
busy_behavior = "ask"   # 実行中に送ったとき: ask / interrupt / queue
glamour = ""            # Markdown のスタイル名か JSON のパス（空なら charla の配色）

[theme]                 # 個別に上書き（空なら背景色に合わせた charla の配色）
accent = "#D7875F"
user = "#87AFD7"
remote = "#AF87D7"      # 他の端末（スマホなど）から送られた入力
```

## ライセンス

MIT（[LICENSE](LICENSE)）
