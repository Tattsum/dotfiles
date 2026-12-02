---
name: dotfiles-memory-review
description: >-
  Claude Code の auto memory（~/.claude/projects/*/memory/）とグローバルの memory
  （~/.claude/global-memory/）を見直し、古い・重複した・効果のない記述を直し・統合し・消し、
  リポジトリに依存しないものをグローバルへ移す。hook・lint・テスト・settings や正本のドキュメントへ
  移せるものは移行案として出す。SessionStart で未見直しの memory の件数が知らされたとき、
  「memory を整理して」「メモリを見直して」「memory を棚卸しして」等で発動。既定は起動した
  リポジトリとグローバルの memory、--all で全プロジェクトとグローバル。memory の外（コード・settings・hook・
  指示文）は変えない。
---

# memory の見直し

判定の基準は [references/rubric.md](references/rubric.md)（観点 1〜11・完了の条件・報告の分類）が正本。
ここには手順だけを書く。サブエージェントにも rubric.md のパスをそのまま渡し、要約して渡さない。

## 前提

- 棚卸しと機械チェックは `memory-inventory`（dotfiles の `tools/memory-inventory/`）で行う。
  `command -v memory-inventory` で見つからなければ、dotfiles の `./install.sh` の再実行を利用者に頼んで止まる。
- 範囲は、既定では起動したリポジトリの memory とグローバルの memory、`--all` では全プロジェクトの memory とグローバルの memory。
- sandbox の Bash からは `~/.claude/projects` と `~/.claude/rules` に書けない。memory の書き換えは Edit / Write ツールで行い、
  削除だけを sandbox の外で `/usr/bin/trash <file>` で行う（1 件ずつ許可を求める）。
- dotfiles は公開リポジトリなので、memory の中身・社内の固有名・リポジトリ名をこのリポジトリに書かない。

## 手順

### 1. 棚卸し

- 既定: `memory-inventory scan --summary`
- `--all`: `memory-inventory scan --all --summary`

終了コードが 0 なら違反なし、1 なら違反あり（`problems` を見る）、2 なら場所を決められないので stderr を見せて止まる。

`notices` を見る。

- `auto-dream-active`: Claude Code の自動整理が同じファイルを書き換える。`.consolidate-lock` の更新日時が 1 時間以内なら、
  書き換えの途中かもしれないので止まって利用者に聞く。それより古ければ続け、報告の「判断が要ること」に自動整理が有効になったことを挙げる。
- `reviewed-at-in-future`: 手順 7 で印を書き直すので続け、報告に挙げる。
- `unresolved-wikilink`: そのファイルを見直す対象に入れ、rubric.md の観点 10 に従って 1 件ずつ判断する。

見直す対象を決める。

- 既定: `memory-inventory scan`（`--summary` を付けない）の各 `scopes[]` で、`memories[].unreviewed` が true のファイル
  （前回の印より後の更新と、印に書いた判断待ち）と、`problems` の出ているファイル。観点 2〜4 の照合には、同じ範囲の残りの memory も読む。
- `--all`: 範囲のすべての memory。一覧は `memory-inventory scan --all` の各 `scopes[].memories[]`。

対象が 0 件で `problems` も無ければ、「見直すものなし」と報告して終わる。

### 2. バックアップ

範囲の memory ディレクトリ（`~/.claude/projects/<key>/memory/`）・`~/.claude/global-memory/`・`~/.claude/rules/global-memory.md` を、
セッションの scratchpad の `memory-backup/` に `cp -Rp` で写す。プロジェクトの分は `memory-backup/<key>/memory/` に写す。
`~/.claude/projects/<key>/` ごと写さない（セッションの transcript が入っていて、数百 MB になることがある）。
グローバルの memory がまだ無い（scan の global の `exists` が false の）ときは、グローバルの分は写さない。

### 3. プロジェクトの memory の見直し

- 既定: 対象が 20 件以下ならメインで、超えるならサブエージェント 1 体で行う。
- `--all`: workflow-authoring スキルを読んでから Workflow のスクリプトを書き、プロジェクトの memory ディレクトリを
  6〜8 のまとまりに分けて並行で見直す。

見直す担当（メインでもサブエージェントでも同じ）には、rubric.md のパス、担当する memory ディレクトリ、対象ファイルの一覧、
グローバルの memory の場所（読むだけ）、手順 1 の scan の JSON のうち担当する範囲の `scopes[]` を渡す。担当の約束は次のとおり。

- rubric.md を読み、観点 1〜11 を対象のすべてのファイルに当てる。
- 書き換えてよいのは、担当する memory ディレクトリの中だけ。全文を Write し直さず Edit で変える。
  書き込みが拒否されたら、書き換えずに新しい本文を返す（メインが適用する）。
- 削除と、別のディレクトリ（グローバル・別のプロジェクト）への移動は実行せず、一覧で返す。並行する担当が同じ索引を書き換えないため。
- ファイルごとに次を返す: rubric.md の報告の分類、理由、推測で補った箇所、移す先（移すとき）、移行案（memory の外へ移せるとき）、
  利用者の判断が要ること。

### 4. 移動と削除（メイン）

- グローバルへ移す: `~/.claude/global-memory/<name>.md` を Write で作り、`~/.claude/rules/global-memory.md` に 1 行足す。
  索引が無ければ、次の形で作る（`@` で始まる語を書かない）。元のファイルは削除の手順で消す。

  ```markdown
  # グローバルの memory

  リポジトリに依存しない記憶の索引。各行の場面に当たるときだけ、リンク先の本文を Read する。

  - 場面 → [タイトル](~/.claude/global-memory/<name>.md)
  ```

- 別のプロジェクトへ移す: 移し先が範囲の中にあるときだけ、その memory ディレクトリに作り、`MEMORY.md` に 1 行足す。
  範囲の外なら移さず、報告の「判断が要ること」に移し先の候補と一緒に挙げる（移し先の索引と印を、今回の機械チェックで確かめられないため）。
- 消す: sandbox の外で `/usr/bin/trash <file>` を 1 件ずつ実行し、索引の行を Edit で消す。
  許可が拒否されたら、索引の行も残し、そのファイルを「手を付けていない」に分類する。

### 5. グローバルの memory の見直し

手順 4 で移ってきたファイルを含めて、グローバルの memory に観点 1〜11 を当てる（手順 3 と同じ約束。`--all` では 1 体で行う）。
既定の実行では、移ってきたファイルか、グローバルの対象ファイルがあるときだけ行う。
ここで別のプロジェクトへ移すと決めたものは、手順 4 と同じ扱いにする。

### 6. 機械チェック

1. `memory-inventory compare --before <バックアップのディレクトリ> --after <今の memory のディレクトリ>`
   （`--before` と `--after` は範囲のプロジェクトとグローバルの分だけ繰り返す）。
   手順 2 で写さなかったグローバルは `--before` に渡さず、手順 4 で新しく作ったときだけ `--after` に渡す。
   - 1 で終わったら、欠けた語ごとに、移し先に書き足すか、消してよい理由を報告に書く。
   - 2 で終わったら、バックアップか今のディレクトリの指定を誤っているので、直して実行し直す。
2. 手順 1 と同じ範囲で `memory-inventory scan` を実行し、0 で終わるまで直す。
   利用者の判断が要るために直せない違反は、そのファイルを判断待ちとして手順 7 の印に書き、報告に挙げる。

### 7. 見直しの印

見直した memory ディレクトリ（範囲のプロジェクトと、手順 5 を行ったならグローバル）ごとに、すべての書き換えのあとで行う。

1. 手順 1 と同じ範囲で `memory-inventory scan` をもう一度実行し、そのディレクトリの `memories[].unreviewed` のうち
   今回見直していないファイルを拾う（見直しの間に、このセッションや別のセッションが書いた memory）。
2. `.reviewed-at` を Write で書く。1 行目は今日の日付、2 行目以降は判断待ちのファイルと前項で拾ったファイルを、
   ディレクトリからの相対パスで 1 行ずつ書く。2 行目以降のファイルは、次の見直しでも未見直しに数えられる。

### 8. 報告

rubric.md の「報告」の分類で、ファイル名つきで報告する。移行案は、移し先・具体案（guard の規則なら止める例と通す例、
テストならテスト名）を添え、実装は `dotfiles-plan-first` で別に進めるよう案内する。
最後に、推測で補った箇所と、利用者の判断が必要なことを挙げる。

## 通知の hook

`claude/settings.json` の `hooks` に次を足すと、起動したリポジトリで前回の見直しより後に更新された memory と判断待ちの memory が
5 件以上あるとき、セッションの開始時にその件数が会話に添えられる。settings.json は sandbox から書けないので、利用者に足してもらう。

```json
"SessionStart": [
  {
    "matcher": "startup",
    "hooks": [
      {
        "type": "command",
        "command": "test -x \"$HOME/.local/bin/memory-inventory\" && \"$HOME/.local/bin/memory-inventory\" hook || true",
        "timeout": 10
      }
    ]
  }
]
```
