dotfiles 管理用リポジトリです。

## セットアップ手順

- **初回 / マシン変更時**
  - このリポジトリを任意の場所に clone します（例：`~/workspace/dotfiles`）
  - リポジトリ直下で以下を実行します：
    - `chmod +x ./install.sh`
    - `./install.sh`

## `install.sh` の方針

- `DOTFILES_DIR` からホームディレクトリ配下へ **シンボリックリンクを張る** ことで設定を一元管理します。
- 共通関数 `link_file <src> <dest>` を使ってリンクを作成します。
  - 例：`link_file "$DOTFILES_DIR/zsh/.zshrc" "$HOME/.zshrc"`

## 設定を追加したいとき

- 例：`zsh` の設定を管理したい場合
  - `zsh/.zshrc` をこのリポジトリに追加
  - `install.sh` に以下のようなブロックを追記：
    - `echo ""`
    - `echo "------------------------------"`
    - `echo "🐚 zsh の設定をリンクします..." `
    - `echo "------------------------------"`
    - `link_file "$DOTFILES_DIR/zsh/.zshrc" "$HOME/.zshrc"`

この README と `install.sh` をベースに、必要な設定を少しずつ追加していく想定です。

## ターミナル IDE 環境（zellij + helix + yazi）

zellij をベースにしたターミナル IDE 環境を管理しています。

- `zellij/config.kdl` — zellij のデフォルトレイアウトを `ide` に設定
- `zellij/layouts/ide.kdl` — 実装用 AI（Implement）とレビュー用 AI（Review）を左右に並べた `ai` タブ（起動時に表示）と、helix を開いた `editor` タブからなる IDE レイアウト
- `helix/config.toml` — helix のキーマップ（`C-y` で yazi をフローティング起動）
- `helix/yazi-picker.sh` — yazi で選択したファイルを helix で開くためのスクリプト
- `bin/ide` — プロジェクト選択 → zellij セッション attach を行う起動スクリプト（`~/.local/bin/ide` にリンク）

これらは `install.sh` 実行時に `~/.config/zellij`・`~/.config/helix`・`~/.local/bin` 配下へシンボリックリンクされます。
`bin/ide` を使うには `~/.local/bin` が `PATH` に含まれている必要があります。

## その他のツール設定

- `git/.gitignore_global` — git のグローバル除外設定（`.gitconfig` の `core.excludesfile` が参照）
- `kitty/` — kitty ターミナルの設定一式（`kitty.conf`・テーマ・スクリプト）。`~/.config/kitty/` 配下へ個別にリンク
- `zed/settings.json` — Zed エディタの個人設定
- `gh/config.yml` — GitHub CLI の設定。**注意**: `gh` は設定変更時にこのファイルを置き換えることがあり、その際 symlink が解除される。気づいたら `./install.sh` を再実行する

## Homebrew パッケージ（Brewfile）

- `brew/Brewfile` に formula・cask・tap を記録しています（`brew bundle dump` で生成）。
- `install.sh` 実行時、`brew` があれば `brew bundle install` で未導入のものをまとめてインストールします（冪等）。
- **パッケージを追加・削除したら Brewfile を更新する**:
  ```sh
  brew bundle dump --force --file=brew/Brewfile
  ```
  `dump` は `installed_on_request` なもの（自分で明示 install したもの）を拾います。検証用に一時的に
  入れたものも残るため、**commit 前に `git diff` を必ずレビューする**こと。`tap` 行には `trusted: true`
  が付くので、サードパーティ tap の信頼宣言をリポジトリに焼き込む点も意識して承認します。
- 不要になったパッケージを Brewfile に揃えて削除したい場合（Brewfile に無いものをアンインストール）:
  ```sh
  brew bundle cleanup --file=brew/Brewfile        # 削除対象の確認（既定は dry-run）
  brew bundle cleanup --force --file=brew/Brewfile  # 実行
  ```
  **自動化しないこと。** Brewfile は削除判断の根拠にできる精度ではなく、依存として入っただけの
  ものまで削除対象に挙がります。
- 充足チェックには `--no-upgrade` を付けます。既定の `brew bundle check` は outdated も未充足として
  扱うため、ChatGPT のようにアプリ自身が更新する cask があると**恒久的に失敗**します:
  ```sh
  brew bundle check --no-upgrade --file=brew/Brewfile
  ```
  なお `check` は Brewfile 記載物の導入有無しか見ません。**実機にあって Brewfile に無いもの（余剰）は
  検出できない**ので、ドリフト確認は `dump` して `git diff` を見る手順で行います。

## launchd の定期ジョブ

`launchd/` 配下の plist を `~/Library/LaunchAgents/` へ配置し、`bin/install-launchagent` で登録します。
`install.sh` からも最後に呼ばれますが、失敗しても他の設定適用は巻き添えにしません。

| ラベル | 内容 | スケジュール |
|---|---|---|
| `com.tatsuma.kano.brew-maintenance` | `brew update` → `upgrade` → `cleanup`（`bin/brew-maintenance`） | 毎日 10:30 |
| `com.tatsuma.prompt-pattern-analysis` | プロンプト履歴のパターン抽出（`claude/prompt-patterns/run-analysis.sh`） | 毎日 11:00 / 19:00 |

```sh
./bin/install-launchagent                                    # 全 plist を登録し直す
./bin/install-launchagent com.tatsuma.kano.brew-maintenance  # ラベル指定
launchctl kickstart -k gui/$(id -u)/<label>                  # 即時実行
launchctl print gui/$(id -u)/<label>                         # 状態確認
launchctl bootout gui/$(id -u)/<label>                       # 停止
```

運用上の注意:

- plist は **symlink ではなく実体をコピー**します。launchd は bootstrap 時に内容をキャッシュするため、
  リンク先を編集しても反映されません。**plist を編集したら必ず `install-launchagent` を叩き直す**こと。
- plist は `$HOME` や `~` を展開しません（誤ったパスを書いても無言で失敗します）。パスは `/bin/zsh -c`
  経由でシェルに展開させ、ログの宛先はスクリプト側のリダイレクトに寄せています。
- `launchctl enable` は自動実行しません。システム設定 → ログイン項目でジョブを意図的にオフにした場合、
  `install.sh` の再実行で黙って再有効化されるのを避けるためです。過去に無効化していて `bootstrap` が
  失敗する場合のみ、案内に従って手動で `launchctl enable` してください。
- brew のジョブは**実行中のアプリを終了させません**（`HOMEBREW_NO_UPGRADE_QUIT_CASKS`）。また
  自己更新する cask には触れません（`HOMEBREW_NO_UPGRADE_AUTO_UPDATES_CASKS`）。
- ログは `~/Library/Logs/brew-maintenance.log`。スクリプトが追記の前に直近 30 実行分へ切り詰めます
  （`KEEP_RUNS` 環境変数で変更可）。旧形式のログは `brew-maintenance.log.legacy` に退避してあります。

## プロンプトパターン解析（prompt-pattern-scan）

`~/.claude/history.jsonl` から繰り返し作業パターンを抽出し、スキル化候補をレポートする仕組みです。

- `skills/src/prompt-pattern-scan/SKILL.md` — 手動起動用の skill
- `claude/prompt-patterns/ANALYSIS_PROMPT.md` — 解析ロジック本体（skill と日次バッチが共有）
- `claude/prompt-patterns/run-analysis.sh` — 日次バッチのランナー
- `launchd/com.tatsuma.prompt-pattern-analysis.plist` — スケジュール定義

**生成物はこのリポジトリで管理しません。** `state.json` / `report-latest.md` /
`classification-rules.json` は履歴の派生物で固有名詞を含み得るため、`~/.claude/prompt-patterns/` に
置いたまま `.gitignore` で除外しています（このリポジトリは public です）。

## Claude Code / Cursor / Codex の運用ルールと Skills

- 全エージェント共通のグローバル指示の正本は `agents/AGENTS.md` です。`./install.sh` により次へ symlink します。
  - Claude Code: `~/.claude/CLAUDE.md`
  - Codex: `~/.codex/AGENTS.md`
- Claude Code だけの指示は `claude/rules/` に置き、`~/.claude/rules/` へ symlink します。
  Codex には届けません。共通ファイルには `@import`・HTML コメント・Claude Code 固有の設定名を書かないでください
  （Codex がこれらを解釈する保証はありません）。
- Cursor へはグローバル指示を自動配布しません。Cursor の User Rules は設定画面でしか登録できないためです。
  必要なら `agents/AGENTS.md` を User Rules に手で貼ってください。
- Skills の正本は `skills/src/` です。`./install.sh` により次へ同じ内容を symlink します。
  - `~/.claude/skills/`
  - `~/.cursor/skills/`
  - `~/.agents/skills/`（Codex）
- ルートの `AGENTS.md` は、このリポジトリで作業するときだけの指示です（Claude Code・Codex・Cursor が読みます）。
  Claude Code は、作業ディレクトリかその上位に `CLAUDE.md`・`.claude/CLAUDE.md`・`CLAUDE.local.md` があると
  `AGENTS.md` を読まなくなるので、このリポジトリにはそれらを置かないでください。
- 指示ファイルを変えたら、新しいセッションで読み込みを確認します。Claude Code は `/context` の Memory files と
  `/doctor prompt-audit`、Codex は起動直後のセッションで確認します。
- `~/.claude/CLAUDE.md` の symlink を張り替える（`install.sh` でリンク先を変える場合を含む）ときは、
  先に Claude Code のセッションをすべて終了してください。起動中のセッションがあると、張り替えたリンクが
  数秒で消えます（2026-10 に実測。リンク先の名前や、張り替えを Claude Code の外で行ったかには関係なく起きた）。

### エージェントの Bash を検査する hook（agent-bash-guard）

`tools/agent-bash-guard/` は、エージェントが Bash を実行する直前に呼ばれる PreToolUse hook です。
sandbox の中で必ず失敗する書き方や、使わないと決めたコマンドを、理由と直し方を添えて拒否します。
コマンド文字列から機械的に判定できる規則は、グローバル指示や skill に文章で書かず、ここに足します。

- 登録先: Claude Code は `claude/settings.json` の `hooks.PreToolUse`、Codex は `codex/hooks.json`
  （`./install.sh` が `~/.codex/hooks.json` へ symlink）。
- 規則: Claude Code には、sandbox 除外コマンド（`gh`・`git commit/push/fetch`・`skill-*`）の複合実行、
  除外コマンドへの `$TMPDIR` の受け渡し、`<(...)`、テンプレートなしの `mktemp`、sandbox 外での `aws`、
  `GOBIN` なしの `go install`、`.git/config` や書き込み禁止パスに触れる git 操作、
  インラインのインタプリタ（`python -c` など）、`rg -rn`、`op` を当てます。Codex には最後の 3 つだけを当てます。
  複合実行は、settings の通信許可（`sandbox.network.allowedDomains` と `WebFetch(domain:…)`）と
  Bash の `allowed_domains` で必要なホストに届くなら止めません。
- ビルド: `./install.sh` が `go build` して `~/.local/bin/agent-bash-guard` に置きます。コードを変えたら
  `./install.sh` を再実行してください。バイナリが無いあいだ、hook は何も止めません。
- Codex は、hook を足したり `codex/hooks.json` を変えたりしたあと、Codex の `/hooks` で信頼を承認するまで
  hook を実行しません。
- テスト: `cd tools/agent-bash-guard && go test ./...`。

### memory の棚卸しツール（memory-inventory）

`tools/memory-inventory/` は、Claude Code の auto memory（`~/.claude/projects/*/memory/`）と、
グローバルの memory（本文は `~/.claude/global-memory/`、索引は `~/.claude/rules/global-memory.md`）を棚卸しします。
`dotfiles-memory-review` skill が、見直しの前後にこれを使います。

- `memory-inventory scan`: 件数・未見直しの件数を JSON で出し、索引と実ファイルの 1 対 1 と frontmatter の形式を確かめます。
  違反があれば 1 で終わります。当たり先の無い `[[...]]` は違反にせず、知らせ（`notices`）として出します。
  既定は起動したリポジトリの memory、`--all` で全プロジェクトです。
- `memory-inventory compare`: 書き換える前と後の memory を比べ、コード片・URL・PR 番号・数値の欠けを出します。
- `memory-inventory hook`: SessionStart hook として、前回の見直し（memory ディレクトリの `.reviewed-at`）より後に
  更新された memory と、`.reviewed-at` の 2 行目以降に書いた判断待ちの memory が 5 件以上あるとき、その件数を会話に添えます。登録の仕方は
  `skills/src/dotfiles-memory-review/SKILL.md` の「通知の hook」にあります。
- ビルド: `./install.sh` が `go build` して `~/.local/bin/memory-inventory` に置きます。
- テスト: `cd tools/memory-inventory && go test ./...`。

`zsh/.zshrc` は、Claude Code のシェル（`CLAUDECODE` が設定されている）では `sed`→`sd` などのモダン CLI への
置き換えと `rm -i` などのエイリアスを張りません。エージェントが素のコマンドの構文で書いても動くようにするためです。

### Codex CLI のステータス行

`~/.codex/config.toml` の `[tui]` に次の `status_line` を設定します。
既存の `[tui]` がある場合は、そのテーブルに追加してください。
`./install.sh` による自動適用は行いません。

```toml
[tui]
status_line = [
  "model-with-reasoning",
  "context-window-size",
  "context-used",
  "estimated-thread-cost",
  "used-tokens",
  "five-hour-limit",
  "weekly-limit",
]
```

Claude Code の表示に合わせ、モデル名・思考レベル・コンテキスト容量・使用率を先頭に置き、
トークン数と5時間／週の利用枠も表示します。推定費用は Codex CLI 0.163.0 では
Enterprise ワークスペース向けで、取得できない場合は表示されません。

設定ファイルを編集した後は Codex CLI を起動し直します。起動中に表示項目や順序を変える場合は
`/statusline` を使います。選択結果は同じ `tui.status_line` に保存されます。
詳細は [公式ドキュメント](https://learn.chatgpt.com/docs/developer-commands?surface=cli#configure-footer-items-with-statusline) を参照してください。

### Codex の Atlassian MCP

`./install.sh` は Codex のユーザー設定に Atlassian MCP
`https://mcp.atlassian.com/v1/mcp` を登録します。初回登録時は Codex CLI が
OAuth 認証を開始します。

OAuth の期限切れや初回認証の中断後は、次のコマンドで再認証します。

```sh
codex mcp login Atlassian
```

OAuth 資格情報や `~/.codex/config.toml` 全体は dotfiles で管理しません。
Codex が追加するプラグイン設定、端末固有パス、project trust と分離するためです。
Claude Code の claude.ai コネクタ認証と Codex の MCP OAuth 認証は別管理のため、
どちらか一方で認証してももう一方には反映されません。

### Cursor / Codex Skills（リポジトリ配布）

- `skills/` 配下に共通 Agent Skill の雛形を置いています。
- 任意のリポジトリへ展開する例:
  - `make -C skills install TARGET=/path/to/repo`
- `.cursor/skills/` と `.agents/skills/`（Codex）の両方へコピーされます。
