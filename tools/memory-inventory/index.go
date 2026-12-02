package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	// mdLinkTargetRe は「](パス)」だけを見る。タイトルの中の ] や [ に左右されないため。
	mdLinkTargetRe = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	atImportRe     = regexp.MustCompile(`(^|\s)@[^\s@]`)
)

func countLines(body string) int {
	if body == "" {
		return 0
	}
	return strings.Count(strings.TrimRight(body, "\n"), "\n") + 1
}

// checkIndex は、索引の行が memory ファイルと 1 対 1 で対応しているか、索引が読み込みの上限に収まるかを確かめる。
func (e env) checkIndex(s *scope, body string, exists bool) {
	indexFile := filepath.Base(s.Index)
	if !exists {
		if s.Files > 0 {
			s.problem(indexFile, "index-missing", fmt.Sprintf("memory が %d 件あるのに索引 %s がありません", s.Files, s.Index))
		}
		return
	}
	s.IndexBytes, s.IndexLines = len(body), countLines(body)
	if s.Kind == "project" && (s.IndexLines > indexMaxLines || s.IndexBytes > indexMaxBytes) {
		s.problem(indexFile, "index-over-limit", fmt.Sprintf("索引が %d 行・%d バイトあります。Claude Code が読むのは先頭 %d 行か %d バイトまでです", s.IndexLines, s.IndexBytes, indexMaxLines, indexMaxBytes))
	}

	inScope := map[string]bool{}
	for _, m := range s.Memories {
		inScope[filepath.Clean(m.path)] = true
	}
	linked := map[string]int{}
	for i, line := range strings.Split(body, "\n") {
		if s.Kind == "global" && atImportRe.MatchString(line) {
			s.problem(indexFile, "index-at-import", fmt.Sprintf("%d 行目: @ で始まる語は、rules のファイルでは別ファイルの取り込みとして解釈されます", i+1))
		}
		for _, l := range mdLinkTargetRe.FindAllStringSubmatch(line, -1) {
			target, _, _ := strings.Cut(l[1], "#")
			if unescaped, err := url.PathUnescape(target); err == nil {
				target = unescaped
			}
			if strings.Contains(target, "://") || !strings.HasSuffix(target, ".md") {
				continue
			}
			p := e.expand(target)
			if !filepath.IsAbs(p) {
				p = filepath.Join(filepath.Dir(s.Index), p)
			}
			p = filepath.Clean(p)
			linked[p]++
			if linked[p] == 2 {
				s.problem(indexFile, "index-duplicate", fmt.Sprintf("%d 行目: %s を指す行が 2 つ以上あります", i+1, target))
			} else if linked[p] == 1 && !inScope[p] {
				if _, err := os.Stat(p); err != nil {
					s.problem(indexFile, "index-dangling", fmt.Sprintf("%d 行目: %s がありません", i+1, target))
				} else {
					s.problem(indexFile, "index-outside-scope", fmt.Sprintf("%d 行目: %s はこの索引の memory ディレクトリの外です", i+1, target))
				}
			}
		}
	}
	for _, m := range s.Memories {
		if linked[filepath.Clean(m.path)] == 0 {
			s.problem(m.File, "not-indexed", "索引から指されていません")
		}
	}
}

// resolveWikiLinks は、本文の [[名前]] が同じ範囲かグローバルの memory の name かファイル名に当たるかを確かめる。
// 当たらないものは違反でなく知らせにする。Claude Code の memory の書き方の指示が、まだ無い memory への [[名前]] を「後で書く印」として認めているため。
func resolveWikiLinks(scopes []scope) {
	global := map[string]bool{}
	for _, s := range scopes {
		if s.Kind == "global" {
			addNames(global, s.Memories)
		}
	}
	for i := range scopes {
		s := &scopes[i]
		known := map[string]bool{}
		for n := range global {
			known[n] = true
		}
		addNames(known, s.Memories)
		for _, m := range s.Memories {
			for _, link := range m.wikiLinks {
				if !known[link] {
					s.notice(m.File, "unresolved-wikilink", "[["+link+"]] に当たる memory がありません（後で書く印か、名前を変えたあとの古いリンクか、memory でないものへのリンクか）")
				}
			}
		}
		sort.SliceStable(s.Problems, func(a, b int) bool { return s.Problems[a].File < s.Problems[b].File })
		sort.SliceStable(s.Notices, func(a, b int) bool { return s.Notices[a].File < s.Notices[b].File })
	}
}

func addNames(set map[string]bool, memories []memoryFile) {
	for _, m := range memories {
		if m.Name != "" {
			set[m.Name] = true
		}
		set[strings.TrimSuffix(filepath.Base(m.File), ".md")] = true
	}
}
