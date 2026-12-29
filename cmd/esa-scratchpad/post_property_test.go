package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// メモとして解析できない本文も改行ごと保ち、現行記事の指定項目だけを返す。
func TestGetPostProperty(t *testing.T) {
	api := setupCLI(t)
	fragments := rapid.SampledFrom([]string{
		entryBlock(entryID, "本文"), "# 見出し\n", "  手書きのメモ🏓  ", "\r\n---\r\n", "\n\n", "![画像](photo.png)",
	})
	rapid.Check(t, func(t *rapid.T) {
		body := strings.Join(rapid.SliceOfN(fragments, 0, 5).Draw(t, "fragments"), "")
		title := rapid.SampledFrom([]string{"既存のメモ", "改題 <&>", "観戦🏓"}).Draw(t, "title")
		path := rapid.SampledFrom([]string{category, "日報/ラクガキ帳/2024/02/29"}).Draw(t, "category")
		tags := rapid.SampledFrom([][]any{nil, {}, {"記録"}, {"観戦🏓", "月曜日", "A"}}).Draw(t, "tags")
		wip := rapid.Bool().Draw(t, "wip")
		rev := rapid.IntRange(1, 1000).Draw(t, "revision")
		*api = fakeESA{post: dailyPost(body)}
		api.post["name"], api.post["category"], api.post["tags"] = title, path, tags
		api.post["wip"], api.post["revision_number"] = wip, rev
		api.post["body_html"], api.post["message"] = "<p>非公開</p>", "非公開の変更理由"

		var out, stderr strings.Builder
		code := run([]string{"get-post", "-p729", "--json"}, &out, &stderr)
		if code != 0 || stderr.Len() != 0 || !slices.Equal(api.requests, []string{getRequest}) {
			t.Fatalf("exit=%d, requests=%v, stderr=%q", code, api.requests, stderr.String())
		}
		if tags == nil {
			tags = []any{}
		}
		want := map[string]any{
			"action": "get-post", "success": true, "post_number": float64(729), "post_url": testURL,
			"revision_number": float64(rev), "title": title, "category": path, "tags": tags, "body": body, "wip": wip,
		}
		var got map[string]any
		if json.Unmarshal([]byte(out.String()), &got) != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %s, want %v", out.String(), want)
		}
	})
}
