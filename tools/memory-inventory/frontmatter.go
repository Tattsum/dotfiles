package main

import (
	"strings"
)

var (
	allowedTopKeys = map[string]bool{"name": true, "description": true, "metadata": true}
	allowedTypes   = map[string]bool{"user": true, "feedback": true, "project": true, "reference": true}
	// harnessStamped は、Claude Code が Write / Edit の保存時に付け直す項目。消しても戻るので違反にしない。
	harnessStamped = map[string]bool{"node_type": true, "originSessionId": true, "modified": true}
)

// frontmatter は memory ファイル先頭の --- で囲んだ部分。YAML のうち memory が使う「key: value」と
// metadata の 1 段（ブロックと {} の記法）だけを読む。
type frontmatter struct {
	present    bool
	terminated bool
	top        map[string]string
	meta       map[string]string
	topKeys    []string
	metaKeys   []string
	malformed  []string
}

func parseFrontmatter(content string) (frontmatter, string) {
	fm := frontmatter{top: map[string]string{}, meta: map[string]string{}}
	content = strings.TrimPrefix(content, string(rune(0xFEFF)))
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if strings.TrimRight(lines[0], " \t") != "---" {
		return fm, content
	}
	fm.present = true
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return fm, ""
	}
	fm.terminated = true

	inMeta, metaIndent := false, -1
	for _, line := range lines[1:end] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		key, val, ok := strings.Cut(trimmed, ":")
		if indent == 0 {
			if !ok {
				fm.malformed = append(fm.malformed, trimmed)
				continue
			}
			val = unquote(val)
			fm.top[key] = val
			fm.topKeys = append(fm.topKeys, key)
			inMeta, metaIndent = key == "metadata" && val == "", -1
			if key == "metadata" && strings.HasPrefix(val, "{") && strings.HasSuffix(val, "}") {
				for pair := range strings.SplitSeq(val[1:len(val)-1], ",") {
					if k, v, ok := strings.Cut(pair, ":"); ok {
						fm.setMeta(strings.TrimSpace(k), v)
					}
				}
			}
			continue
		}
		if !inMeta || !ok || strings.HasPrefix(trimmed, "- ") {
			continue
		}
		if metaIndent < 0 {
			metaIndent = indent
		}
		if indent == metaIndent {
			fm.setMeta(key, val)
		}
	}
	return fm, strings.Join(lines[end+1:], "\n")
}

func (fm *frontmatter) setMeta(key, val string) {
	fm.meta[key] = withoutComment(unquote(val))
	fm.metaKeys = append(fm.metaKeys, key)
}

func unquote(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
		return v[1 : len(v)-1]
	}
	return v
}

// withoutComment は「 #」以降を落とす。name や description には使わない。「PR #95」のような本文の # を消してしまうため。
func withoutComment(v string) string {
	if before, _, ok := strings.Cut(v, " #"); ok {
		return strings.TrimSpace(before)
	}
	return v
}

func checkFrontmatter(s *scope, m *memoryFile) {
	fm := m.frontmatter
	switch {
	case !fm.present:
		s.problem(m.File, "frontmatter-missing", "先頭に --- で囲んだ frontmatter がありません")
		return
	case !fm.terminated:
		s.problem(m.File, "frontmatter-unterminated", "frontmatter を閉じる --- がありません")
		return
	}
	for _, line := range fm.malformed {
		s.problem(m.File, "frontmatter-malformed", "「key: value」の形になっていない行があります: "+line)
	}
	const format = " は決まった形式（name / description / metadata.type）にない項目です"
	for _, k := range fm.topKeys {
		if !allowedTopKeys[k] {
			s.problem(m.File, "field-unexpected", k+format)
		}
	}
	for _, k := range fm.metaKeys {
		if k != "type" && !harnessStamped[k] {
			s.problem(m.File, "field-unexpected", "metadata."+k+format)
		}
	}
	for _, f := range []struct{ key, value string }{{"name", m.Name}, {"description", m.Description}, {"metadata.type", m.Type}} {
		if f.value == "" {
			s.problem(m.File, "field-missing", f.key+" がありません")
		}
	}
	if m.Type != "" && !allowedTypes[m.Type] {
		s.problem(m.File, "type-invalid", "metadata.type「"+m.Type+"」は user / feedback / project / reference のどれでもありません")
	}
}
