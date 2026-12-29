package main

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/syou6162/esa-go/scratchpad"
)

type entrySummary struct {
	TimestampID string `json:"timestamp_id"`
	DisplayTime string `json:"display_time"`
	FirstLine   string `json:"first_line"`
	EntryURL    string `json:"entry_url"`
}

func entryURL(postURL string, id scratchpad.TimestampID) string {
	base, _, _ := strings.Cut(postURL, "#")
	return scratchpad.EntryURL(base, id)
}

func (r result) permalink() string {
	return entryURL(r.post.URL, r.timestamp)
}

func (r result) jsonData(action string) map[string]any {
	data := map[string]any{"action": action, "success": true}
	if action == "list-allowed-tags" {
		data["allowed_tags"] = r.allowedTags
		return data
	}
	data["post_number"] = r.post.Number
	data["post_url"] = r.post.URL
	data["revision_number"] = r.post.RevisionNumber
	if !r.timestamp.IsZero() {
		data["timestamp_id"] = r.timestamp.String()
	}
	switch action {
	case "add-tag", "remove-tag":
		data["changed"] = r.changed
		fallthrough
	case "list-tags":
		tags := r.post.Tags
		if tags == nil {
			tags = []string{}
		}
		data["tags"] = tags
	case "list":
		data["entries"] = r.entries
	case "get":
		data["display_time"] = r.timestamp.DisplayTime()
		data["text"] = r.text
		fallthrough
	case "add", "edit":
		data["entry_url"] = r.permalink()
	}
	return data
}

func (r result) print(w io.Writer, action string) {
	switch action {
	case "list-allowed-tags":
		if len(r.allowedTags) == 0 {
			fmt.Fprintln(w, "許可されたタグはありません")
		}
		for _, tag := range r.allowedTags {
			if tag.Description == "" {
				fmt.Fprintln(w, tag.Name)
			} else {
				fmt.Fprintf(w, "%s  %s\n", tag.Name, tag.Description)
			}
		}
		return
	case "list", "get", "list-tags", "add-tag", "remove-tag":
		fmt.Fprintf(w, "投稿 #%d (リビジョン %d): %s\n", r.post.Number, r.post.RevisionNumber, terminalText(r.post.URL))
	default:
		fmt.Fprintf(w, "✓ %s\n  投稿: %s\n", r.message, terminalText(r.post.URL))
	}
	switch action {
	case "list-tags", "add-tag", "remove-tag":
		if r.message != "" {
			fmt.Fprintln(w, "✓", r.message)
		}
		if len(r.post.Tags) == 0 {
			fmt.Fprintln(w, "タグはありません")
		}
		for _, tag := range r.post.Tags {
			fmt.Fprintln(w, terminalText(tag))
		}
	case "list":
		if len(r.entries) == 0 {
			fmt.Fprintln(w, "エントリはありません")
		}
		for _, item := range r.entries {
			fmt.Fprintf(w, "%s  %s  %s\n", item.DisplayTime, item.TimestampID, displayText(item.FirstLine))
			printPermalink(w, item.EntryURL)
		}
	case "get":
		fmt.Fprintf(w, "%s  %s\n", r.timestamp.DisplayTime(), r.timestamp.String())
		printPermalink(w, r.permalink())
		fmt.Fprintln(w, displayText(r.text))
	default:
		if !r.timestamp.IsZero() {
			fmt.Fprintln(w, "  タイムスタンプ:", r.timestamp.DisplayTime())
		}
		if action == "add" || action == "edit" {
			printPermalink(w, r.permalink())
		}
	}
}

func displayText(text string) string {
	if text == "" {
		return "(本文なし)"
	}
	return terminalText(text)
}

// 共有メモの制御文字で端末を操作させない。Markdownの改行とタブは残す。
// JSONには適用せず、読み取った本文をそのまま復元できるようにする。
func terminalText(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if isTerminalControl(r) {
			return unicode.ReplacementChar
		}
		return r
	}, text)
}

func isTerminalControl(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
}

func printPermalink(w io.Writer, url string) {
	if url != "" {
		fmt.Fprintln(w, "  メモ:", terminalText(url))
	}
}
