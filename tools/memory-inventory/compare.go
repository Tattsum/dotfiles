package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// tokenRes は、書き直しで落としてはいけない語（コード片・URL・PR 番号・数値や日付）を拾う。
// 先の正規表現ほど優先し、先に拾った語の中にある語（URL の中の数字など）は拾わない。
var tokenRes = []*regexp.Regexp{
	regexp.MustCompile("`([^`\n]+)`"),
	regexp.MustCompile(`https?://[^\s)>\]]+`),
	regexp.MustCompile(`#\d+`),
	regexp.MustCompile(`\b\d[\d.,:/_-]*\d\b`),
}

type missingTokens struct {
	File   string   `json:"file"`
	Tokens []string `json:"tokens"`
}

type comparison struct {
	Checked int             `json:"checked_files"`
	Missing []missingTokens `json:"missing"`
}

func tokens(text string) []string {
	var taken [][2]int
	inside := func(start, end int) bool {
		for _, t := range taken {
			if t[0] <= start && end <= t[1] {
				return true
			}
		}
		return false
	}
	seen := map[string]bool{}
	var out []string
	for _, re := range tokenRes {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			if inside(m[0], m[1]) {
				continue
			}
			taken = append(taken, [2]int{m[0], m[1]})
			start, end := m[len(m)-2], m[len(m)-1]
			if partOfLongerWord(text, start, end) {
				continue
			}
			if t := text[start:end]; !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

func isWordByte(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	c := s[i]
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// partOfLongerWord は、s[start:end] がより長い語の一部か。右へは英数字か「. _ - / :」の次の英数字で続いていれば、
// 左へは英数字が直に付いていれば一部とみなす。左の記号は見ない。bin/x を ~/.dotfiles/bin/x に、09-07 を 2026-09-07 に
// 書き換えたのは、上位のパスや年を足しただけで中身は残っているため。
func partOfLongerWord(s string, start, end int) bool {
	if isWordByte(s, start-1) || isWordByte(s, end) {
		return true
	}
	return end < len(s) && strings.IndexByte("._-/:", s[end]) >= 0 && isWordByte(s, end+1)
}

// present は、token が corpus に、より長い語の一部としてでなく現れるか。#12 が #123 の中で、v1.2 が v1.2.3 の中で見つかったことにしないため。
func present(corpus, token string) bool {
	for from := 0; ; {
		i := strings.Index(corpus[from:], token)
		if i < 0 {
			return false
		}
		i += from
		if !partOfLongerWord(corpus, i, i+len(token)) {
			return true
		}
		from = i + 1
	}
}

// comparableText は、description と本文を返す。Claude Code が保存のたびに書き換える項目の時刻や ID を拾わないため。
func comparableText(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	fm, body := parseFrontmatter(string(b))
	if !fm.present {
		return string(b)
	}
	return fm.top["description"] + "\n" + body
}

// memoryFilesIn は、ディレクトリなら memory として読まれるファイルを、ファイルならそのファイルを返す。索引（MEMORY.md）は含めない。
func memoryFilesIn(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			if filepath.Base(p) != indexName {
				out = append(out, p)
			}
			continue
		}
		walkMemoryFiles(p, func(path, _ string, _ fs.FileInfo) { out = append(out, path) })
	}
	return out, nil
}

var errNothingToCompare = errors.New("比べる memory がありません")

// compareTokens は、書き換える前の各 memory の語が、書き換えたあとの memory 全体のどこかに残っているかを確かめる。
// 移動や統合で別のファイルに移った語も残っているとみなすため、ファイル同士ではなく全体と比べる。
func compareTokens(before, after []string) (comparison, error) {
	afterFiles, err := memoryFilesIn(after)
	if err != nil {
		return comparison{}, err
	}
	beforeFiles, err := memoryFilesIn(before)
	if err != nil {
		return comparison{}, err
	}
	if len(beforeFiles) == 0 {
		return comparison{}, errNothingToCompare
	}
	var corpus strings.Builder
	for _, f := range afterFiles {
		corpus.WriteString(comparableText(f))
		corpus.WriteByte('\n')
	}
	all := corpus.String()
	c := comparison{Checked: len(beforeFiles), Missing: []missingTokens{}}
	for _, f := range beforeFiles {
		var missing []string
		for _, t := range tokens(comparableText(f)) {
			if !present(all, t) {
				missing = append(missing, t)
			}
		}
		if len(missing) > 0 {
			c.Missing = append(c.Missing, missingTokens{File: f, Tokens: missing})
		}
	}
	return c, nil
}
