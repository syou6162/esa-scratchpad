package main

import (
	"errors"
	"regexp"
	"strings"

	"github.com/syou6162/esa-go/scratchpad"
)

// ParseEntries で検証済みの本文から、行頭または区切り直後のアンカーの位置を得る。
// 本文に埋め込まれたリンクや Markdown 表の区切り行 (---|---) は対象外。
var (
	entryAnchor     = regexp.MustCompile(`(?:^|[\r\n])(?:---)?(<a id="([0-9]{12})" href="#[0-9]+">[^<]+</a> )`)
	entrySeparator  = regexp.MustCompile(`(?:\r\n?|\n)---(?:[\r\n]|$|<)`)
	lineEnding      = regexp.MustCompile(`\r\n?|\n`)
	finalLineEnding = regexp.MustCompile(`(?:\r\n?|\n)$`)
)

func firstLineEnding(s string) string {
	if eol := lineEnding.FindString(s); eol != "" {
		return eol
	}
	return "\n"
}

// 記事全体を Entries.Body で組み直すと、別のメモの順序や改行まで
// 変更されて3方向マージで競合するため、元の Markdown の対象範囲だけを変える。
func changeEntry(body, action string, entry scratchpad.Entry) (string, error) {
	anchors := entryAnchor.FindAllStringSubmatchIndex(body, -1)
	for i, anchor := range anchors {
		start, textStart := anchor[2], anchor[3]
		id := body[anchor[4]:anchor[5]]
		switch strings.Compare(id, entry.ID()) {
		case -1:
			// 手で並べ替えた記事でも、最初に見つかった古いメモの直前に挿入する。
			if action == "add" {
				eol := firstLineEnding(body[start:])
				return body[:start] + entryBlockMarkdown(entry, eol) + eol + eol + body[start:], nil
			}
		case 0:
			if action == "delete" {
				if i+1 == len(anchors) {
					return strings.TrimRight(body[:start], "\r\n"), nil
				}
				return body[:start] + body[anchors[i+1][2]:], nil
			}
			// パーサーは区切り直前の改行と、本文末の改行1つを除く。
			text := body[textStart:]
			eol := firstLineEnding(text)
			if sep := entrySeparator.FindStringIndex(text); sep != nil {
				text = text[:sep[0]]
			}
			end := textStart + len(text) - len(finalLineEnding.FindString(text))
			return body[:textStart] + lineEnding.ReplaceAllLiteralString(entry.Text, eol) + body[end:], nil
		}
	}
	if action != "add" {
		return "", errors.New("更新対象のメモの位置を確認できません")
	}
	eol := firstLineEnding(body)
	block := entryBlockMarkdown(entry, eol)
	if len(anchors) == 0 {
		return block, nil
	}
	// 手書きの記事で末尾に区切りがない場合も、直前のメモの本文は変えない。
	if !entrySeparator.MatchString(body[anchors[len(anchors)-1][3]:]) {
		if tail := finalLineEnding.FindString(body); tail != "" {
			body += tail + "---"
		} else {
			body += eol + eol + "---"
		}
	}
	return body + eol + eol + block, nil
}

func entryBlockMarkdown(entry scratchpad.Entry, eol string) string {
	return lineEnding.ReplaceAllLiteralString(scratchpad.Entries{entry}.Body(), eol)
}
