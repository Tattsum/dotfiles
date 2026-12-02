// memory-inventory は、Claude Code の auto memory を棚卸しし、索引との対応・frontmatter の形式を確かめ、当たり先の無い [[...]] を知らせる。
//
// 使い方:
//
//	memory-inventory scan [--all | --memory-dir DIR | --project DIR] [--summary]
//	memory-inventory hook [--threshold N] < SessionStart hook の入力 JSON
//	memory-inventory compare --before PATH... --after PATH...
//
// scan と compare は、違反や欠けが無ければ 0、あれば 1、使い方の誤りや対象が見つからないときは 2 で終わる。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		_, _ = fmt.Fprintln(os.Stderr, "使い方: memory-inventory scan|hook|compare [flags]")
		os.Exit(2)
	}
	e := defaultEnv()
	switch os.Args[1] {
	case "scan":
		os.Exit(runScan(os.Args[2:], os.Stdout, os.Stderr, e, defaultProjectDir()))
	case "hook":
		runHook(os.Args[2:], os.Stdin, os.Stdout, e, os.Getenv("CLAUDE_PROJECT_DIR"))
	case "compare":
		os.Exit(runCompare(os.Args[2:], os.Stdout, os.Stderr))
	default:
		_, _ = fmt.Fprintf(os.Stderr, "不明なサブコマンド: %s（scan|hook|compare）\n", os.Args[1])
		os.Exit(2)
	}
}

func defaultEnv() env {
	home, _ := os.UserHomeDir()
	configDir := os.Getenv("CLAUDE_CONFIG_DIR")
	if configDir == "" {
		configDir = filepath.Join(home, ".claude")
	}
	return env{home: home, configDir: configDir, managedDir: "/Library/Application Support/ClaudeCode", git: runGit}
}

func defaultProjectDir() string {
	if d := os.Getenv("CLAUDE_PROJECT_DIR"); d != "" {
		return d
	}
	d, _ := os.Getwd()
	return d
}

func runGit(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

type report struct {
	Scopes   []scope `json:"scopes"`
	Problems int     `json:"problems"`
}

// buildReport は、指定した memory ディレクトリにグローバルの memory を加えて棚卸しする。
func buildReport(e env, dirs []string) report {
	var scopes []scope
	for _, d := range dirs {
		scopes = append(scopes, e.scanScope("project", d, filepath.Join(d, indexName)))
	}
	scopes = append(scopes, e.scanScope("global", e.globalDir(), e.globalIndex()))
	resolveWikiLinks(scopes)
	r := report{Scopes: scopes}
	for _, s := range scopes {
		r.Problems += len(s.Problems)
	}
	return r
}

func runScan(args []string, stdout, stderr io.Writer, e env, projectDir string) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	all := fs.Bool("all", false, "全プロジェクトの memory を対象にする")
	memoryDir := fs.String("memory-dir", "", "この memory ディレクトリだけを対象にする")
	project := fs.String("project", projectDir, "このディレクトリで起動したときの memory を対象にする")
	summary := fs.Bool("summary", false, "memory ごとの一覧を省き、件数と違反だけを出す")
	if fs.Parse(args) != nil {
		return 2
	}

	var dirs []string
	switch {
	case *all:
		dirs = e.allProjectMemoryDirs()
	default:
		d := e.expand(*memoryDir)
		if d == "" {
			var err error
			if d, err = e.projectMemoryDir(*project); err != nil {
				_, _ = fmt.Fprintln(stderr, err)
				return 2
			}
		}
		if info, err := os.Stat(d); err != nil || !info.IsDir() {
			_, _ = fmt.Fprintf(stderr, "memory ディレクトリがありません: %s\n", d)
			return 2
		}
		dirs = []string{d}
	}

	r := buildReport(e, dirs)
	if *summary {
		for i := range r.Scopes {
			r.Scopes[i].Memories = nil
		}
	}
	writeJSON(stdout, r)
	if r.Problems > 0 {
		return 1
	}
	return 0
}

// runHook は SessionStart hook として、前回の見直しより後に更新された memory が閾値以上あるときだけ、その事実を 1 行出す。
func runHook(args []string, stdin io.Reader, stdout io.Writer, e env, projectDir string) {
	// 壊れたときにセッションの開始を邪魔するより、何も出さない（通知は補助で、見直しの必須条件ではない）。
	defer func() { _ = recover() }()

	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	threshold := fs.Int("threshold", 5, "通知する未見直しの件数")
	if fs.Parse(args) != nil {
		return
	}
	if projectDir == "" {
		var in struct {
			Cwd string `json:"cwd"`
		}
		_ = json.NewDecoder(stdin).Decode(&in)
		projectDir = in.Cwd
	}
	if projectDir == "" {
		return
	}
	dir, err := e.projectMemoryDir(projectDir)
	if err != nil {
		return
	}
	unreviewed, total, r := countUnreviewed(dir)
	if total == 0 || unreviewed < *threshold {
		return
	}
	_, _ = fmt.Fprintln(stdout, hookMessage(dir, unreviewed, total, r.at))
}

func hookMessage(dir string, unreviewed, total int, reviewedAt time.Time) string {
	const pointer = "整理するときは dotfiles-memory-review スキルを使えます。"
	if reviewedAt.IsZero() {
		return fmt.Sprintf("auto memory（%s）には見直しの記録が無く、memory が %d 件あります。%s", dir, total, pointer)
	}
	return fmt.Sprintf("auto memory（%s）に、前回の見直し（%s）より後に追加・更新された memory と判断待ちの memory が %d 件あります（全 %d 件）。%s",
		dir, reviewedAt.Format("2006-01-02"), unreviewed, total, pointer)
}

func runCompare(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var before, after []string
	fs.Func("before", "書き換える前の memory（ディレクトリかファイル。複数指定可）", func(v string) error { before = append(before, v); return nil })
	fs.Func("after", "書き換えたあとの memory（ディレクトリかファイル。複数指定可）", func(v string) error { after = append(after, v); return nil })
	if fs.Parse(args) != nil {
		return 2
	}
	if len(before) == 0 || len(after) == 0 {
		_, _ = fmt.Fprintln(stderr, "--before と --after を 1 つ以上ずつ指定してください")
		return 2
	}
	c, err := compareTokens(before, after)
	if err != nil {
		if !errors.Is(err, errNothingToCompare) {
			err = fmt.Errorf("比べる対象を読めません: %w", err)
		}
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	writeJSON(stdout, c)
	if len(c.Missing) > 0 {
		return 1
	}
	return 0
}
