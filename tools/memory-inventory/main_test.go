package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// projectEnv は、/src/repo の memory を ~/.claude/projects/-src-repo/memory に持つ環境を作る。
func projectEnv(t *testing.T) (env, string) {
	t.Helper()
	home := t.TempDir()
	e := env{home: home, configDir: filepath.Join(home, ".claude"), managedDir: filepath.Join(home, "managed"),
		git: fakeGit(map[string]string{commonDirArgs: "/src/repo/.git"})}
	return e, filepath.Join(e.projectsDir(), "-src-repo", "memory")
}

func writeMemories(t *testing.T, dir string, n int) {
	t.Helper()
	var names []string
	for i := range n {
		name := string(rune('a'+i)) + ".md"
		writeFile(t, filepath.Join(dir, name), memoryDoc(strings.TrimSuffix(name, ".md"), "user", ""))
		names = append(names, name)
	}
	writeFile(t, filepath.Join(dir, indexName), indexOf(names...))
}

func TestRunHook(t *testing.T) {
	cases := []struct {
		name       string
		memories   int
		threshold  string
		projectDir string
		stdin      string
		wantSubstr string // 空なら何も出さない
	}{
		{name: "未見直しが閾値未満なら何も出さない", memories: 4, threshold: "5", projectDir: "/src/repo"},
		{name: "未見直しが閾値以上なら件数と記録の有無を 1 行で出す", memories: 5, threshold: "5", projectDir: "/src/repo", wantSubstr: "見直しの記録が無く、memory が 5 件"},
		{name: "CLAUDE_PROJECT_DIR が空なら入力の cwd から決める", memories: 1, threshold: "1", stdin: `{"cwd":"/src/repo/sub"}`, wantSubstr: "memory が 1 件"},
		{name: "CLAUDE_PROJECT_DIR があれば入力を読まずに決める", memories: 3, threshold: "1", projectDir: "/src/repo", stdin: "not json", wantSubstr: "memory が 3 件"},
		{name: "どちらも無ければ何も出さない", memories: 3, threshold: "1"},
		{name: "memory ディレクトリが無ければ何も出さない", memories: 0, threshold: "0", projectDir: "/src/repo"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, dir := projectEnv(t)
			writeMemories(t, dir, c.memories)
			var out bytes.Buffer
			runHook([]string{"--threshold", c.threshold}, strings.NewReader(c.stdin), &out, e, c.projectDir)
			got := out.String()
			if c.wantSubstr == "" {
				if got != "" {
					t.Errorf("出力 = %q, want 空", got)
				}
				return
			}
			if !strings.Contains(got, c.wantSubstr) || strings.Count(got, "\n") != 1 {
				t.Errorf("出力 = %q, want %q を含む 1 行", got, c.wantSubstr)
			}
		})
	}
}

func TestHookMessageAfterReview(t *testing.T) {
	got := hookMessage("/m", 6, 20, time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	want := "前回の見直し（2026-12-01）より後に追加・更新された memory と判断待ちの memory が 6 件あります（全 20 件）"
	if !strings.Contains(got, want) {
		t.Errorf("hookMessage = %q, want %q を含む", got, want)
	}
}

func TestRunScanExitCode(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		broken   bool
		noMemory bool
		wantCode int
	}{
		{name: "違反が無ければ 0 で終わる", wantCode: 0},
		{name: "違反があれば 1 で終わる", broken: true, wantCode: 1},
		{name: "--memory-dir で指した範囲を棚卸しする", args: []string{"--memory-dir", "DIR"}, broken: true, wantCode: 1},
		{name: "--memory-dir の指す先が無ければ 2 で終わる", args: []string{"--memory-dir", "DIR/none"}, wantCode: 2},
		{name: "起動したリポジトリに memory ディレクトリが無ければ 2 で終わる", noMemory: true, wantCode: 2},
		{name: "不明なフラグは 2 で終わる", args: []string{"--nope"}, wantCode: 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, dir := projectEnv(t)
			if !c.noMemory {
				writeMemories(t, dir, 2)
			}
			if c.broken {
				writeFile(t, filepath.Join(dir, "orphan.md"), memoryDoc("orphan", "user", ""))
			}
			args := append([]string(nil), c.args...)
			for i, a := range args {
				args[i] = strings.Replace(a, "DIR", dir, 1)
			}
			var out, errOut bytes.Buffer
			code := runScan(args, &out, &errOut, e, "/src/repo")
			if code != c.wantCode {
				t.Fatalf("exit = %d, want %d (stderr=%s)", code, c.wantCode, errOut.String())
			}
			if code == 2 {
				return
			}
			var r report
			if err := json.Unmarshal(out.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
			if len(r.Scopes) != 2 || r.Scopes[0].Dir != dir || r.Scopes[1].Kind != "global" {
				t.Errorf("対象の memory とグローバルの 2 つの範囲を返す: %+v", r.Scopes)
			}
		})
	}
}

func TestRunScanSummaryOmitsMemories(t *testing.T) {
	e, dir := projectEnv(t)
	writeMemories(t, dir, 2)
	var out bytes.Buffer
	runScan([]string{"--summary"}, &out, &bytes.Buffer{}, e, "/src/repo")
	if strings.Contains(out.String(), `"memories"`) || !strings.Contains(out.String(), `"files": 2`) {
		t.Errorf("--summary は件数を残し、memory ごとの一覧を省く: %s", out.String())
	}
}

func TestCompareTokens(t *testing.T) {
	original := memoryDoc("a", "project", "PR #95 で `go test ./...` を 2026-11-20 に通した。https://example.com/x を参照。`v1.2` と別に 1.2 秒。17.5KB→9.2KB。")
	cases := []struct {
		name  string
		after map[string]string
		want  []string
	}{
		{name: "語がすべて残っていれば欠けは無い", after: map[string]string{"a.md": original}},
		{
			name: "別のファイルへ移った語も残っているとみなす",
			after: map[string]string{
				"x.md": memoryDoc("x", "project", "PR #95・2026-11-20・https://example.com/x・1.2 秒"),
				"y.md": memoryDoc("y", "project", "`go test ./...` と `v1.2`"),
			},
		},
		{
			name:  "落ちたコード片・URL・PR 番号・日付・数値を出す",
			after: map[string]string{"a.md": memoryDoc("a", "project", "テストを通した。")},
			want:  []string{"go test ./...", "v1.2", "https://example.com/x", "#95", "2026-11-20", "1.2"},
		},
		{
			name:  "長い語の一部として現れただけでは残っているとみなさない",
			after: map[string]string{"a.md": memoryDoc("a", "project", "PR #950、`go test ./...x`、2026-11-201、https://example.com/xy、v1.2.3、11.2")},
			want:  []string{"go test ./...", "v1.2", "https://example.com/x", "#95", "2026-11-20", "1.2"},
		},
		{
			name:  "索引にだけ残った語は残っているとみなさない",
			after: map[string]string{"a.md": memoryDoc("a", "project", "`go test ./...` `v1.2` https://example.com/x 2026-11-20 1.2"), indexName: "- [a](a.md) PR #95\n"},
			want:  []string{"#95"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			before, after := filepath.Join(root, "before"), filepath.Join(root, "after")
			writeFile(t, filepath.Join(before, "a.md"), original)
			writeFile(t, filepath.Join(before, indexName), "- [a](a.md) 索引だけの語 #12345\n")
			if err := os.MkdirAll(after, 0o755); err != nil {
				t.Fatal(err)
			}
			for f, content := range c.after {
				writeFile(t, filepath.Join(after, f), content)
			}
			got, err := compareTokens([]string{before}, []string{after})
			if err != nil {
				t.Fatal(err)
			}
			if got.Checked != 1 {
				t.Errorf("索引を除いた memory だけを比べる: checked = %d", got.Checked)
			}
			var missing []string
			for _, m := range got.Missing {
				missing = append(missing, m.Tokens...)
			}
			if strings.Join(missing, ",") != strings.Join(c.want, ",") {
				t.Errorf("missing = %v, want %v", missing, c.want)
			}
		})
	}
}

func TestCompareAcceptsPrefixedRewrite(t *testing.T) {
	cases := []struct {
		name, before, after string
		wantMissing         bool
	}{
		{name: "上位のパスを前に足した書き換えは残っているとみなす", before: "`bin/build-ca-bundle` で作る", after: "`~/.dotfiles/bin/build-ca-bundle` で作る"},
		{name: "年を前に足した日付は残っているとみなす", before: "09-07 に実測", after: "2026-09-07 に実測"},
		{name: "前に英数字が直に付いた数値は別の数値とみなす", before: "1.2 秒", after: "11.2 秒", wantMissing: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "before", "a.md"), memoryDoc("a", "user", c.before))
			writeFile(t, filepath.Join(root, "after", "a.md"), memoryDoc("a", "user", c.after))
			got, err := compareTokens([]string{filepath.Join(root, "before")}, []string{filepath.Join(root, "after")})
			if err != nil {
				t.Fatal(err)
			}
			if (len(got.Missing) > 0) != c.wantMissing {
				t.Errorf("missing = %+v, want missing=%v", got.Missing, c.wantMissing)
			}
		})
	}
}

func TestCompareIgnoresHarnessStampedFields(t *testing.T) {
	root := t.TempDir()
	stamped := "---\nname: a\ndescription: d\nmetadata:\n  type: user\n  originSessionId: 11111111-2222\n  modified: 2026-10-01T00:00:00.000Z\n---\n本文\n"
	writeFile(t, filepath.Join(root, "before", "a.md"), stamped)
	writeFile(t, filepath.Join(root, "after", "a.md"), memoryDoc("a", "user", "本文"))
	got, err := compareTokens([]string{filepath.Join(root, "before")}, []string{filepath.Join(root, "after")})
	if err != nil || len(got.Missing) != 0 {
		t.Errorf("保存時に付け直される項目の値は比べない: %+v %v", got.Missing, err)
	}
}

func TestRunCompareExitCode(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "before", "a.md"), memoryDoc("a", "user", "`x`"))
	writeFile(t, filepath.Join(root, "after", "a.md"), memoryDoc("a", "user", "`x`"))
	writeFile(t, filepath.Join(root, "dropped", "a.md"), memoryDoc("a", "user", ""))
	writeFile(t, filepath.Join(root, "index-only", indexName), "- [a](a.md)\n")
	cases := []struct {
		name          string
		before, after string
		want          int
	}{
		{name: "欠けが無ければ 0 で終わる", before: "before", after: "after", want: 0},
		{name: "欠けがあれば 1 で終わる", before: "before", after: "dropped", want: 1},
		{name: "--before の指す先が無ければ 2 で終わる", before: "none", after: "after", want: 2},
		{name: "--after の指す先が無ければ 2 で終わる", before: "before", after: "none", want: 2},
		{name: "比べる memory が 1 件も無ければ 2 で終わる", before: "index-only", after: "after", want: 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			args := []string{"--before", filepath.Join(root, c.before), "--after", filepath.Join(root, c.after)}
			if got := runCompare(args, &bytes.Buffer{}, &bytes.Buffer{}); got != c.want {
				t.Errorf("exit = %d, want %d", got, c.want)
			}
		})
	}
}
