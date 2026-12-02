package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func memoryDoc(name, typ, body string) string {
	return "---\nname: " + name + "\ndescription: " + name + " の説明\nmetadata:\n  type: " + typ + "\n---\n\n" + body + "\n"
}

func indexOf(files ...string) string {
	var b strings.Builder
	for _, f := range files {
		fmt.Fprintf(&b, "- 場面 → [%s](%s) — 一言\n", f, f)
	}
	return b.String()
}

func problemKeys(s scope) []string {
	var out []string
	for _, p := range s.Problems {
		out = append(out, p.Kind+":"+p.File)
	}
	sort.Strings(out)
	return out
}

func scanProject(dir string) scope {
	return env{home: dir}.scanScope("project", dir, filepath.Join(dir, indexName))
}

func TestScanScopeProblems(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string // memory ディレクトリからの相対パス → 中身。MEMORY.md は索引
		want  []string          // kind:file
	}{
		{
			name:  "決まった形式で索引と 1 対 1 なら違反は無い",
			files: map[string]string{"a.md": memoryDoc("a", "feedback", "本文"), "MEMORY.md": indexOf("a.md")},
		},
		{
			name: "Claude Code が保存時に付ける 3 項目は違反にしない",
			files: map[string]string{
				"a.md":      "---\nname: a\ndescription: d\nmetadata:\n  node_type: memory\n  type: project\n  originSessionId: 0000\n  modified: 2026-11-20T03:19:56.240Z\n---\n本文\n",
				"MEMORY.md": indexOf("a.md"),
			},
		},
		{
			name: "BOM・値の後ろのコメント・{} の記法の metadata も読める",
			files: map[string]string{
				"a.md":      string(rune(0xFEFF)) + "---\nname: a\ndescription: d\nmetadata:\n  type: user # 利用者の好み\n---\n本文\n",
				"b.md":      "---\nname: b\ndescription: d\nmetadata: {type: feedback, node_type: memory}\n---\n本文\n",
				"MEMORY.md": indexOf("a.md", "b.md"),
			},
		},
		{
			name: "決まった形式にない項目は違反にする",
			files: map[string]string{
				"a.md":      "---\nname: a\ndescription: d\ntags: x\nmetadata:\n  type: user\n  reviewed: 2026-12-01\n---\n本文\n",
				"MEMORY.md": indexOf("a.md"),
			},
			want: []string{"field-unexpected:a.md", "field-unexpected:a.md"},
		},
		{
			name: "metadata の外に置いた type は違反にし、metadata.type の欠けも出す",
			files: map[string]string{
				"a.md":      "---\nname: a\ndescription: d\ntype: user\n---\n本文\n",
				"MEMORY.md": indexOf("a.md"),
			},
			want: []string{"field-missing:a.md", "field-unexpected:a.md"},
		},
		{
			name: "name・description・metadata.type の欠けをそれぞれ出す",
			files: map[string]string{
				"a.md":      "---\nmetadata:\n  node_type: memory\n---\n本文\n",
				"MEMORY.md": indexOf("a.md"),
			},
			want: []string{"field-missing:a.md", "field-missing:a.md", "field-missing:a.md"},
		},
		{
			name:  "type が 4 種類のどれでもなければ違反にする",
			files: map[string]string{"a.md": memoryDoc("a", "note", "本文"), "MEMORY.md": indexOf("a.md")},
			want:  []string{"type-invalid:a.md"},
		},
		{
			name:  "frontmatter が無いファイルを違反にする",
			files: map[string]string{"a.md": "# 見出しだけ\n", "MEMORY.md": indexOf("a.md")},
			want:  []string{"frontmatter-missing:a.md"},
		},
		{
			name:  "frontmatter が閉じていないファイルを違反にする",
			files: map[string]string{"a.md": "---\nname: a\n", "MEMORY.md": indexOf("a.md")},
			want:  []string{"frontmatter-unterminated:a.md"},
		},
		{
			name: "索引から指されていない memory を出す",
			files: map[string]string{
				"a.md": memoryDoc("a", "user", ""), "b.md": memoryDoc("b", "user", ""), "MEMORY.md": indexOf("a.md"),
			},
			want: []string{"not-indexed:b.md"},
		},
		{
			name:  "索引が指す先が無ければ出す",
			files: map[string]string{"a.md": memoryDoc("a", "user", ""), "MEMORY.md": indexOf("a.md", "gone.md")},
			want:  []string{"index-dangling:MEMORY.md"},
		},
		{
			name:  "同じ memory を指す索引の行が 2 つあれば出す",
			files: map[string]string{"a.md": memoryDoc("a", "user", ""), "MEMORY.md": indexOf("a.md", "a.md")},
			want:  []string{"index-duplicate:MEMORY.md"},
		},
		{
			name: "URL エンコードされたパスと、] を含むタイトルのリンクも memory に対応づける",
			files: map[string]string{
				"g h.md":    memoryDoc("g", "user", ""),
				"a.md":      memoryDoc("a", "user", ""),
				"MEMORY.md": "- 場面 → [g](g%20h.md)\n- 場面 → [t [x]](./a.md#節)\n",
			},
		},
		{
			name:  "memory があるのに索引が無ければ出す",
			files: map[string]string{"a.md": memoryDoc("a", "user", "")},
			want:  []string{"index-missing:MEMORY.md"},
		},
		{
			name: "索引が 200 行を超えたら出す",
			files: map[string]string{
				"a.md": memoryDoc("a", "user", ""), "MEMORY.md": indexOf("a.md") + strings.Repeat("\n", 200) + "末尾\n",
			},
			want: []string{"index-over-limit:MEMORY.md"},
		},
		{
			name: "同じ name の memory が 2 つあれば両方に出す",
			files: map[string]string{
				"a.md": memoryDoc("same", "user", ""), "b.md": memoryDoc("same", "user", ""), "MEMORY.md": indexOf("a.md", "b.md"),
			},
			want: []string{"duplicate-name:a.md", "duplicate-name:b.md"},
		},
		{
			name: "サブディレクトリの memory も索引との対応を確かめる",
			files: map[string]string{
				"topic/a.md": memoryDoc("a", "user", ""), "topic/b.md": memoryDoc("b", "user", ""), "MEMORY.md": indexOf("topic/a.md"),
			},
			want: []string{"not-indexed:topic/b.md"},
		},
		{
			name: "ドットファイル・どの階層の予約ディレクトリ・MEMORY.md・md 以外も memory として数えない",
			files: map[string]string{
				"a.md":              memoryDoc("a", "user", ""),
				".reviewed-at":      "2026-12-01",
				".hidden/x.md":      "x",
				"team/shared.md":    "x",
				"logs/2026.md":      "x",
				"sessions/s.md":     "x",
				"proposals/p.md":    "x",
				"sub/logs/deep.md":  "x",
				"sub/MEMORY.md":     "x",
				"notes.txt":         "x",
				"MEMORY.md":         indexOf("a.md"),
				"nested/teams/t.md": memoryDoc("t", "user", ""),
			},
			want: []string{"not-indexed:nested/teams/t.md"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for rel, content := range c.files {
				writeFile(t, filepath.Join(dir, rel), content)
			}
			s := scanProject(dir)
			got := problemKeys(s)
			want := append([]string(nil), c.want...)
			sort.Strings(want)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("problems = %v, want %v\n%+v", got, want, s.Problems)
			}
		})
	}
}

func TestScanScopeGlobalIndex(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "global-memory")
	index := filepath.Join(home, ".claude", "rules", "global-memory.md")
	writeFile(t, filepath.Join(dir, "a.md"), memoryDoc("a", "feedback", ""))
	writeFile(t, filepath.Join(dir, "b.md"), memoryDoc("b", "feedback", ""))
	writeFile(t, index, "# グローバルの memory\n\n- 場面 → [a](~/.claude/global-memory/a.md)\n- 場面 → [b]("+filepath.Join(dir, "b.md")+") @types を参照\n")

	s := env{home: home}.scanScope("global", dir, index)
	got := problemKeys(s)
	want := []string{"index-at-import:global-memory.md"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("~ と絶対パスのリンクを本文に対応づけ、@ で始まる語だけを出す: got %v, want %v", got, want)
	}
	if s.IndexLines != 4 {
		t.Errorf("IndexLines = %d, want 4", s.IndexLines)
	}
}

func TestScanScopeMissingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "none")
	s := env{}.scanScope("global", dir, filepath.Join(dir, "index.md"))
	if s.Exists || len(s.Problems) != 0 {
		t.Errorf("ディレクトリも索引も無ければ、存在しない範囲として違反を出さない: %+v", s)
	}
}

func TestScanScopeUnreviewed(t *testing.T) {
	marker := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name        string
		marker      string // .reviewed-at の中身。空なら印を置かない
		mtimes      map[string]time.Time
		want        int
		wantPending []string
	}{
		{
			name:   "印が無ければすべて未見直し",
			mtimes: map[string]time.Time{"a.md": marker, "b.md": marker},
			want:   2,
		},
		{
			name:   "印より後に更新された memory だけを未見直しに数える",
			marker: "2026-12-01\n",
			mtimes: map[string]time.Time{"a.md": marker.Add(-time.Hour), "b.md": marker.Add(time.Second), "c.md": marker},
			want:   1,
		},
		{
			name:        "印の 2 行目以降に書いた判断待ちの memory は、印より前の更新でも未見直しに数える",
			marker:      "2026-12-01\nb.md\n\n",
			mtimes:      map[string]time.Time{"a.md": marker.Add(-time.Hour), "b.md": marker.Add(-time.Hour)},
			want:        1,
			wantPending: []string{"b.md"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			var names []string
			for f, mt := range c.mtimes {
				p := filepath.Join(dir, f)
				writeFile(t, p, memoryDoc(strings.TrimSuffix(f, ".md"), "user", ""))
				if err := os.Chtimes(p, mt, mt); err != nil {
					t.Fatal(err)
				}
				names = append(names, f)
			}
			writeFile(t, filepath.Join(dir, indexName), indexOf(names...))
			if c.marker != "" {
				p := filepath.Join(dir, reviewedMarker)
				writeFile(t, p, c.marker)
				if err := os.Chtimes(p, marker, marker); err != nil {
					t.Fatal(err)
				}
			}
			s := scanProject(dir)
			if s.Unreviewed != c.want {
				t.Errorf("Unreviewed = %d, want %d", s.Unreviewed, c.want)
			}
			if strings.Join(s.Pending, ",") != strings.Join(c.wantPending, ",") {
				t.Errorf("Pending = %v, want %v", s.Pending, c.wantPending)
			}
			if unreviewed, total, _ := countUnreviewed(dir); unreviewed != c.want || total != len(c.mtimes) {
				t.Errorf("hook 用の数え方も同じ結果にする: countUnreviewed = %d/%d", unreviewed, total)
			}
		})
	}
}

func TestScanScopeNotices(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		mtime  time.Time
		want   string
		detail string
	}{
		{name: "自動整理のロックがあれば、更新日時つきで知らせる", file: dreamLock, mtime: time.Date(2026, 11, 30, 1, 2, 3, 0, time.UTC), want: "auto-dream-active", detail: "2026-11-30"},
		{name: "見直しの印の時刻が未来なら知らせる", file: reviewedMarker, mtime: time.Now().Add(24 * time.Hour), want: "reviewed-at-in-future"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, c.file)
			writeFile(t, p, "x")
			if err := os.Chtimes(p, c.mtime, c.mtime); err != nil {
				t.Fatal(err)
			}
			s := scanProject(dir)
			if len(s.Notices) != 1 || s.Notices[0].Kind != c.want || !strings.Contains(s.Notices[0].Detail, c.detail) || len(s.Problems) != 0 {
				t.Errorf("違反でなく知らせとして出す: notices=%+v problems=%+v", s.Notices, s.Problems)
			}
		})
	}
}

func TestResolveWikiLinks(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "project")
	global := filepath.Join(home, "global")
	body := "[[b]] [[a-name]] [[g-name]] [[g-file|別名]] [[b#節]] [[b.md]] [[nowhere]]\n" +
		"`[[ -f x ]]` は bash の書き方。\n```sh\n[[ -n \"$x\" ]] && echo\n```\n"
	writeFile(t, filepath.Join(project, "a.md"), memoryDoc("a-name", "user", body))
	writeFile(t, filepath.Join(project, "b.md"), memoryDoc("b-name", "user", ""))
	writeFile(t, filepath.Join(project, indexName), indexOf("a.md", "b.md"))
	writeFile(t, filepath.Join(global, "g-file.md"), memoryDoc("g-name", "user", "[[a-name]]"))
	writeFile(t, filepath.Join(home, "global-index.md"), indexOf(filepath.Join(global, "g-file.md")))

	e := env{home: home}
	scopes := []scope{
		e.scanScope("project", project, filepath.Join(project, indexName)),
		e.scanScope("global", global, filepath.Join(home, "global-index.md")),
	}
	resolveWikiLinks(scopes)

	if got := scopes[0].Notices; len(got) != 1 || got[0].Kind != "unresolved-wikilink" || !strings.Contains(got[0].Detail, "nowhere") {
		t.Errorf("同じ範囲とグローバルの name かファイル名に当たる [[...]] と、コードの中は通し、当たらないものだけを知らせる: %+v", got)
	}
	if got := scopes[1].Notices; len(got) != 1 || got[0].File != "g-file.md" {
		t.Errorf("グローバルからプロジェクトの memory への [[...]] は当たらないものとして知らせる: %+v", got)
	}
	if len(scopes[0].Problems) != 0 || len(scopes[1].Problems) != 0 {
		t.Errorf("当たらない [[...]] は違反に数えない: %+v %+v", scopes[0].Problems, scopes[1].Problems)
	}
}
