package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectKey(t *testing.T) {
	cases := []struct {
		name, path, want string
	}{
		{name: "スラッシュとドットを - にする", path: "/Users/a/.dotfiles", want: "-Users-a--dotfiles"},
		{name: "英数字はそのまま残す", path: "/src/Repo2", want: "-src-Repo2"},
		{name: "日本語は 1 文字を 1 つの - にする", path: "/作業", want: "---"},
		{name: "BMP 外の文字は 2 つの - にする", path: "/a😀", want: "-a--"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := projectKey(c.path); got != c.want {
				t.Errorf("projectKey(%q) = %q, want %q", c.path, got, c.want)
			}
		})
	}
}

// fakeGit は、git の引数ごとに決めた答えを返す。答えの無い引数は git の外として失敗させる。
func fakeGit(answers map[string]string) func(string, ...string) (string, error) {
	return func(_ string, args ...string) (string, error) {
		if out, ok := answers[strings.Join(args, " ")]; ok {
			return out, nil
		}
		return "", errors.New("not a git repository")
	}
}

const (
	commonDirArgs = "rev-parse --path-format=absolute --git-common-dir"
	topLevelArgs  = "rev-parse --show-toplevel"
)

func TestProjectMemoryDir(t *testing.T) {
	longBase := "/" + strings.Repeat("a", 250)
	longPrefix := projectKey(longBase)[:maxProjectKeyLen]
	cases := []struct {
		name         string
		git          map[string]string
		userSettings string
		managed      string
		projectDirs  []string // 既存の ~/.claude/projects/ 配下のディレクトリ
		projectDir   string
		want         string // configDir からの相対。~ で始まるものは home からの相対
		wantErr      bool
	}{
		{
			name:       "git のトップで起動したらトップのパスから決める",
			git:        map[string]string{commonDirArgs: "/src/repo/.git", topLevelArgs: "/src/repo"},
			projectDir: "/src/repo",
			want:       "projects/-src-repo/memory",
		},
		{
			name:       "サブディレクトリで起動しても git のトップのパスから決める",
			git:        map[string]string{commonDirArgs: "/src/repo/.git", topLevelArgs: "/src/repo"},
			projectDir: "/src/repo/sub/dir",
			want:       "projects/-src-repo/memory",
		},
		{
			name:       "worktree で起動したら本体リポジトリのパスから決める",
			git:        map[string]string{commonDirArgs: "/src/repo/.git", topLevelArgs: "/src/repo-wt"},
			projectDir: "/src/repo-wt",
			want:       "projects/-src-repo/memory",
		},
		{
			name:       "共通の git ディレクトリが .git でなければトップのパスから決める",
			git:        map[string]string{commonDirArgs: "/src/super/.git/modules/sub", topLevelArgs: "/src/super/sub"},
			projectDir: "/src/super/sub",
			want:       "projects/-src-super-sub/memory",
		},
		{
			name:       "git の外なら起動したディレクトリから決める",
			projectDir: "/opt/plain",
			want:       "projects/-opt-plain/memory",
		},
		{
			name:         "ユーザーの settings に autoMemoryDirectory があればそれを使う",
			git:          map[string]string{commonDirArgs: "/src/repo/.git"},
			userSettings: `{"autoMemoryDirectory": "~/mem"}`,
			projectDir:   "/src/repo",
			want:         "~/mem",
		},
		{
			name:         "組織管理の autoMemoryDirectory はユーザーより優先する",
			userSettings: `{"autoMemoryDirectory": "~/mine"}`,
			managed:      `{"autoMemoryDirectory": "/srv/policy-mem"}`,
			projectDir:   "/src/repo",
			want:         "/srv/policy-mem",
		},
		{
			name:        "200 文字を超えるパスは、先頭が一致する既存のディレクトリが 1 つなら使う",
			git:         map[string]string{commonDirArgs: longBase + "/.git"},
			projectDirs: []string{longPrefix + "-abc123"},
			projectDir:  longBase,
			want:        "projects/" + longPrefix + "-abc123/memory",
		},
		{
			name:       "200 文字を超えるパスで、既存のディレクトリが無ければ決めない",
			git:        map[string]string{commonDirArgs: longBase + "/.git"},
			projectDir: longBase,
			wantErr:    true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			e := env{home: home, configDir: filepath.Join(home, ".claude"), managedDir: filepath.Join(home, "managed"), git: fakeGit(c.git)}
			writeFile(t, filepath.Join(e.configDir, "settings.json"), c.userSettings)
			writeFile(t, filepath.Join(e.managedDir, "managed-settings.json"), c.managed)
			for _, d := range c.projectDirs {
				if err := os.MkdirAll(filepath.Join(e.projectsDir(), d), 0o755); err != nil {
					t.Fatal(err)
				}
			}

			got, err := e.projectMemoryDir(c.projectDir)
			if c.wantErr {
				if err == nil {
					t.Fatalf("err = nil, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := c.want
			switch {
			case strings.HasPrefix(want, "~/"):
				want = filepath.Join(home, want[2:])
			case !filepath.IsAbs(want):
				want = filepath.Join(e.configDir, want)
			}
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

func TestAllProjectMemoryDirs(t *testing.T) {
	home := t.TempDir()
	e := env{home: home, configDir: filepath.Join(home, ".claude"), git: fakeGit(nil)}
	for _, d := range []string{"projects/-b/memory", "projects/-a/memory", "projects/-c"} {
		if err := os.MkdirAll(filepath.Join(e.configDir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(e.configDir, "projects", "-d", "memory"), "memory という名前のファイル")

	got := e.allProjectMemoryDirs()
	want := []string{filepath.Join(e.projectsDir(), "-a", "memory"), filepath.Join(e.projectsDir(), "-b", "memory")}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("memory ディレクトリを持つプロジェクトだけを名前順に返す: got %q, want %q", got, want)
	}
}

// writeFile は、content が空でなければ親ディレクトリごと書く。
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if content == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
