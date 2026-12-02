package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maxProjectKeyLen = 200

// env は、Claude Code の設定ディレクトリと git の呼び出し口。テストでは差し替える。
type env struct {
	home       string
	configDir  string
	managedDir string
	git        func(dir string, args ...string) (string, error)
}

func (e env) projectsDir() string    { return filepath.Join(e.configDir, "projects") }
func (e env) globalDir() string      { return filepath.Join(e.configDir, "global-memory") }
func (e env) globalIndex() string    { return filepath.Join(e.configDir, "rules", "global-memory.md") }
func (e env) expand(p string) string { return expandHome(p, e.home) }

func expandHome(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

// projectKey は、Claude Code が絶対パスから ~/.claude/projects/ 配下のディレクトリ名を作る規則を写したもの。
func projectKey(path string) string {
	var b strings.Builder
	for _, r := range path {
		switch {
		case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z', '0' <= r && r <= '9':
			b.WriteRune(r)
		case r > 0xFFFF:
			// JS の replace は UTF-16 の単位で置き換えるので、BMP 外の文字は 1 つでなく 2 つの - になる。
			b.WriteString("--")
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// autoMemoryDirectory は、組織管理とユーザーの settings にある autoMemoryDirectory を、組織管理を優先して返す。
func (e env) autoMemoryDirectory() string {
	files := []string{filepath.Join(e.managedDir, "managed-settings.json")}
	if extra, err := filepath.Glob(filepath.Join(e.managedDir, "managed-settings.d", "*.json")); err == nil {
		files = append(files, extra...)
	}
	// プロジェクトの settings は読まない。Claude Code は checked-in の値を安全のため無視する。
	files = append(files, filepath.Join(e.configDir, "settings.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s struct {
			AutoMemoryDirectory string `json:"autoMemoryDirectory"`
		}
		if json.Unmarshal(b, &s) == nil && s.AutoMemoryDirectory != "" {
			return e.expand(s.AutoMemoryDirectory)
		}
	}
	return ""
}

// memoryBase は、Claude Code が memory の置き場を決めるときに使うプロジェクトのパスを返す。
// git の中なら本体リポジトリのトップ（worktree でも本体側）、git の外なら起動したディレクトリそのもの。
func (e env) memoryBase(projectDir string) string {
	dir, err := filepath.Abs(projectDir)
	if err != nil {
		dir = projectDir
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	if common, err := e.git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil && filepath.Base(common) == ".git" {
		return filepath.Dir(common)
	}
	if top, err := e.git(dir, "rev-parse", "--show-toplevel"); err == nil && top != "" {
		return top
	}
	return dir
}

func (e env) projectMemoryDir(projectDir string) (string, error) {
	if d := e.autoMemoryDirectory(); d != "" {
		return d, nil
	}
	key := projectKey(e.memoryBase(projectDir))
	if len(key) <= maxProjectKeyLen {
		return filepath.Join(e.projectsDir(), key, "memory"), nil
	}
	// 長いパスの末尾に付くハッシュは Claude Code の内部関数に依存するので、計算せず既存のディレクトリ名から引く。
	matches, _ := filepath.Glob(filepath.Join(e.projectsDir(), key[:maxProjectKeyLen]+"-*"))
	if len(matches) == 1 {
		return filepath.Join(matches[0], "memory"), nil
	}
	return "", fmt.Errorf("パスが %d 文字を超えるため memory ディレクトリを決められません（%s-* に当たるディレクトリが %d 件）", maxProjectKeyLen, key[:maxProjectKeyLen], len(matches))
}

func (e env) allProjectMemoryDirs() []string {
	dirs, _ := filepath.Glob(filepath.Join(e.projectsDir(), "*", "memory"))
	if d := e.autoMemoryDirectory(); d != "" {
		dirs = append(dirs, d)
	}
	seen := map[string]bool{}
	var out []string
	for _, d := range dirs {
		if info, err := os.Stat(d); err != nil || !info.IsDir() || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}
