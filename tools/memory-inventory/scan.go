package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	indexName      = "MEMORY.md"
	reviewedMarker = ".reviewed-at"
	dreamLock      = ".consolidate-lock"
	indexMaxLines  = 200
	indexMaxBytes  = 25_000
)

// reservedDirs は、Claude Code が memory ディレクトリの中で別の用途に使うディレクトリ名。どの階層でも memory として読まない。
var reservedDirs = map[string]bool{"team": true, "logs": true, "sessions": true, "proposals": true}

var (
	wikiLinkRe = regexp.MustCompile(`\[\[([^\[\]\n]+)\]\]`)
	fenceRe    = regexp.MustCompile("(?ms)^[ \t]*(?:```|~~~).*?^[ \t]*(?:```|~~~)[ \t]*$")
	codeSpanRe = regexp.MustCompile("`[^`\n]*`")
)

type memoryFile struct {
	File        string `json:"file"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Bytes       int64  `json:"bytes"`
	Modified    string `json:"modified"`
	Unreviewed  bool   `json:"unreviewed"`

	path        string
	frontmatter frontmatter
	wikiLinks   []string
}

type finding struct {
	File   string `json:"file,omitempty"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

type scope struct {
	Kind       string         `json:"kind"`
	Dir        string         `json:"dir"`
	Index      string         `json:"index"`
	Exists     bool           `json:"exists"`
	ReviewedAt string         `json:"reviewed_at,omitempty"`
	Pending    []string       `json:"pending,omitempty"`
	Files      int            `json:"files"`
	Bytes      int64          `json:"bytes"`
	Unreviewed int            `json:"unreviewed"`
	Types      map[string]int `json:"types"`
	IndexLines int            `json:"index_lines"`
	IndexBytes int            `json:"index_bytes"`
	Memories   []memoryFile   `json:"memories,omitempty"`
	Problems   []finding      `json:"problems"`
	Notices    []finding      `json:"notices"`
}

func (s *scope) problem(file, kind, detail string) {
	s.Problems = append(s.Problems, finding{File: file, Kind: kind, Detail: detail})
}

func (s *scope) notice(file, kind, detail string) {
	s.Notices = append(s.Notices, finding{File: file, Kind: kind, Detail: detail})
}

// walkMemoryFiles は、Claude Code が memory として読むファイルを辿る。
// .md だけを対象にし、MEMORY.md・ドットで始まる要素・予約されたディレクトリを除く。
func walkMemoryFiles(root string, fn func(path, rel string, info fs.FileInfo)) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == root {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.IsDir() && reservedDirs[d.Name()] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") || d.Name() == indexName {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		fn(path, filepath.ToSlash(rel), info)
		return nil
	})
}

// review は、memory ディレクトリの .reviewed-at が表す見直しの記録。
// 更新日時が見直しの時刻で、2 行目以降は見直しても判断待ちで残したファイル（ディレクトリからの相対パス）。
type review struct {
	at      time.Time
	pending map[string]bool
}

func readReview(dir string) review {
	r := review{pending: map[string]bool{}}
	path := filepath.Join(dir, reviewedMarker)
	info, err := os.Stat(path)
	if err != nil {
		return r
	}
	r.at = info.ModTime()
	if b, err := os.ReadFile(path); err == nil {
		lines := strings.Split(string(b), "\n")
		for _, l := range lines[1:] {
			if l = strings.TrimSpace(l); l != "" {
				r.pending[l] = true
			}
		}
	}
	return r
}

func (r review) unreviewed(rel string, modTime time.Time) bool {
	return r.at.IsZero() || modTime.After(r.at) || r.pending[rel]
}

// countUnreviewed は、本文を読まずに未見直しの件数だけを数える（SessionStart のたびに走る hook 用）。
func countUnreviewed(dir string) (unreviewed, total int, r review) {
	r = readReview(dir)
	walkMemoryFiles(dir, func(_, rel string, info fs.FileInfo) {
		total++
		if r.unreviewed(rel, info.ModTime()) {
			unreviewed++
		}
	})
	return unreviewed, total, r
}

// scanScope は、1 つの memory ディレクトリとその索引を読み、件数・未見直しの数・形式の違反を集める。
// 当たり先の無い [[...]] は、グローバルの名前も要るので resolveWikiLinks で後から判定する。
func (e env) scanScope(kind, dir, index string) scope {
	s := scope{Kind: kind, Dir: dir, Index: index, Types: map[string]int{}, Problems: []finding{}, Notices: []finding{}}
	_, dirErr := os.Stat(dir)
	indexBody, indexErr := os.ReadFile(index)
	if dirErr != nil && indexErr != nil {
		return s
	}
	s.Exists = true

	r := readReview(dir)
	if !r.at.IsZero() {
		s.ReviewedAt = r.at.Format(time.RFC3339)
		if r.at.After(time.Now().Add(time.Minute)) {
			s.notice(reviewedMarker, "reviewed-at-in-future", "見直しの印の時刻が未来です。その時刻までの更新が未見直しに数えられません")
		}
	}
	for p := range r.pending {
		s.Pending = append(s.Pending, p)
	}
	sort.Strings(s.Pending)
	if info, err := os.Stat(filepath.Join(dir, dreamLock)); err == nil {
		s.notice(dreamLock, "auto-dream-active", fmt.Sprintf("Claude Code の自動整理（Auto Dream）が動いた形跡があります（%s の更新日時 %s）", dreamLock, info.ModTime().Format(time.RFC3339)))
	}

	walkMemoryFiles(dir, func(path, rel string, info fs.FileInfo) {
		s.Memories = append(s.Memories, readMemory(path, rel, info, r))
	})
	s.Files = len(s.Memories)
	names := map[string][]string{}
	for i := range s.Memories {
		m := &s.Memories[i]
		s.Bytes += m.Bytes
		if m.Unreviewed {
			s.Unreviewed++
		}
		if m.Type != "" {
			s.Types[m.Type]++
		}
		checkFrontmatter(&s, m)
		if m.Name != "" {
			names[m.Name] = append(names[m.Name], m.File)
		}
	}
	for name, files := range names {
		if len(files) > 1 {
			for _, f := range files {
				s.problem(f, "duplicate-name", "name「"+name+"」が "+strings.Join(files, "、")+" で重複しています")
			}
		}
	}
	e.checkIndex(&s, string(indexBody), indexErr == nil)
	return s
}

func readMemory(path, rel string, info fs.FileInfo, r review) memoryFile {
	m := memoryFile{
		File:       rel,
		Bytes:      info.Size(),
		Modified:   info.ModTime().Format(time.RFC3339),
		Unreviewed: r.unreviewed(rel, info.ModTime()),
		path:       path,
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	fm, body := parseFrontmatter(string(b))
	m.frontmatter = fm
	m.Name, m.Description, m.Type = fm.top["name"], fm.top["description"], fm.meta["type"]
	prose := codeSpanRe.ReplaceAllString(fenceRe.ReplaceAllString(body, ""), "")
	for _, l := range wikiLinkRe.FindAllStringSubmatch(prose, -1) {
		target, _, _ := strings.Cut(l[1], "|")
		target, _, _ = strings.Cut(target, "#")
		m.wikiLinks = append(m.wikiLinks, strings.TrimSuffix(strings.TrimSpace(target), ".md"))
	}
	return m
}
