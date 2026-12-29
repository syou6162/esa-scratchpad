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

func (r result) revisionNumber() int {
	if r.revision != nil {
		return r.revision.Number
	}
	return r.post.RevisionNumber
}

func jsonTags(tags []string) []string {
	if tags == nil {
		return []string{}
	}
	return tags
}

func (r result) jsonData(action string) map[string]any {
	data := map[string]any{"action": action, "success": true}
	if action == "list-allowed-tags" {
		data["allowed_tags"] = r.allowedTags
		return data
	}
	data["post_number"] = r.post.Number
	data["post_url"] = r.post.URL
	data["revision_number"] = r.revisionNumber()
	if !r.timestamp.IsZero() {
		data["timestamp_id"] = r.timestamp.String()
	}
	switch action {
	case "get-post":
		data["title"], data["category"] = r.post.Name, r.post.Category
		data["tags"], data["body"], data["wip"] = jsonTags(r.post.Tags), r.post.BodyMD, r.post.WIP
	case "rollback":
		data["restored_from_revision_number"] = r.rollback.target
		data["previous_revision_number"] = r.rollback.expected
	case "add-tag", "remove-tag":
		data["changed"] = r.changed
		fallthrough
	case "list-tags":
		data["tags"] = jsonTags(r.post.Tags)
	case "list-revisions":
		h := r.history
		data["revisions"] = h.revisions
		data["prev_page"], data["next_page"] = h.prev, h.next
		if h.page > 0 {
			data["page"] = h.page
		}
		if h.perPage > 0 {
			data["per_page"] = h.perPage
		}
		if h.total > 0 {
			data["total_count"] = h.total
		}
		if h.omitted > 0 {
			data["omitted_count"] = h.omitted
		}
	case "get-revision":
		rev := r.revision
		data["updated_at"], data["updated_by"] = rev.UpdatedAt, rev.UpdatedBy
		data["revision_message"] = rev.Message
		data["title"], data["tags"] = rev.title, jsonTags(rev.tags)
		data["body"], data["diff"] = rev.body, rev.diff
		if rev.diffOmitted {
			data["diff_omitted"] = true
		}
	case "list":
		data["entries"] = r.entries
	case "upsert":
		data["operation"] = r.operation
		data["entry_url"] = r.permalink()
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
	case "rollback":
		fmt.Fprintf(w, "✓ 投稿 #%d をリビジョン %d の内容に復元しました (リビジョン %d → %d)\n  投稿: %s\n",
			r.post.Number, r.rollback.target, r.rollback.expected, r.post.RevisionNumber, terminalText(r.post.URL))
		return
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
	case "list", "get", "get-post", "list-tags", "add-tag", "remove-tag", "list-revisions", "get-revision":
		fmt.Fprintf(w, "投稿 #%d (リビジョン %d): %s\n", r.post.Number, r.revisionNumber(), terminalText(r.post.URL))
	default:
		fmt.Fprintf(w, "✓ %s\n  投稿: %s\n", r.message, terminalText(r.post.URL))
	}
	switch action {
	case "get-post":
		fmt.Fprintf(w, "カテゴリ: %s\nWIP: %t\n", terminalText(r.post.Category), r.post.WIP)
		printPostContent(w, r.post.Name, r.post.Tags, r.post.BodyMD)
	case "list-revisions":
		r.history.print(w)
	case "get-revision":
		r.revision.print(w)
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
		if action == "add" || action == "edit" || action == "upsert" {
			printPermalink(w, r.permalink())
		}
	}
}

func (rev revisionSummary) print(w io.Writer) {
	fmt.Fprintf(w, "%d  %s  %s  %q\n", rev.Number, rev.UpdatedAt, terminalText(rev.UpdatedBy), terminalText(rev.Message))
}

func (h revisionPage) print(w io.Writer) {
	if len(h.revisions) == 0 {
		fmt.Fprintln(w, "このページに表示できる履歴はありません")
	}
	for _, rev := range h.revisions {
		rev.print(w)
	}
	if h.omitted > 0 {
		fmt.Fprintf(w, "現在のカテゴリと一致しない版を%d件省略しました\n", h.omitted)
	}
	var size string
	if h.perPage > 0 {
		size = fmt.Sprintf(" --per-page %d", h.perPage)
	}
	if h.prev != nil {
		fmt.Fprintf(w, "前のページ: --page %d%s\n", *h.prev, size)
	}
	if h.next != nil {
		fmt.Fprintf(w, "次のページ: --page %d%s\n", *h.next, size)
	}
}

func printPostContent(w io.Writer, title string, tags []string, body string) {
	fmt.Fprintln(w, "タイトル:", terminalText(title))
	fmt.Fprintln(w, "タグ:", terminalText(strings.Join(tags, ", ")))
	fmt.Fprintln(w, "本文:")
	fmt.Fprintln(w, displayText(body))
}

func (rev revisionDetail) print(w io.Writer) {
	rev.revisionSummary.print(w)
	printPostContent(w, rev.title, rev.tags, rev.body)
	if rev.diffOmitted {
		fmt.Fprintln(w, "直前の版が同じカテゴリであることを確認できないため差分を省略しました")
	} else if rev.diff != "" {
		fmt.Fprintln(w, "差分:")
		fmt.Fprintln(w, terminalText(rev.diff))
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
