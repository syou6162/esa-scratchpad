package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// 同じ秒に並ぶメモから1件を選ぶ。古い版では記事を変えず、最新版なら
// 対象だけを編集・削除し、曜日タグのない記事でもタグを送り直さない。
func TestEntryUpdateProperty(t *testing.T) {
	api := setupCLI(t)
	notes := rapid.SampledFrom([]string{"短文", "記録🏓\n- 詳細", "画像\n![写真](photo.png)"})
	rapid.Check(t, func(t *rapid.T) {
		hour := rapid.IntRange(0, 23).Draw(t, "hour")
		id := func(i int) string { return fmt.Sprintf("%02d3059%06d", hour, i) }
		blocks := make([]string, rapid.IntRange(1, 7).Draw(t, "count"))
		for i := range blocks {
			blocks[i] = entryBlock(id(len(blocks)-1-i), notes.Draw(t, "text"))
		}
		before := strings.Join(blocks, "\n\n")
		tags := rapid.SampledFrom([][]string{nil, {}, {"手動"}, {"卓球", "月曜日"}}).Draw(t, "tags")
		revision := rapid.IntRange(2, 1000).Draw(t, "revision")
		*api = fakeESA{post: dailyPost(before, tags...)}
		api.post["revision_number"] = revision
		api.post["updated_by"] = map[string]any{"screen_name": "editor"}

		i := rapid.IntRange(0, len(blocks)-1).Draw(t, "target")
		target := id(len(blocks) - 1 - i)
		action := rapid.SampledFrom([]string{"edit", "delete"}).Draw(t, "action")
		args := []string{action, "-p729", "-t", target, "--json"}
		message := "エントリ削除"
		if action == "edit" {
			message = "エントリ修正"
			text := "修正後\n" + notes.Draw(t, "replacement")
			args = append(args, "--text", text)
			blocks[i] = entryBlock(target, text)
		} else {
			blocks = slices.Delete(blocks, i, i+1)
		}

		var out, stderr strings.Builder
		code := run(append(args, fmt.Sprintf("--expected-revision=%d", revision-1)), &out, &stderr)
		if code != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), "最新版") ||
			!slices.Equal(api.requests, []string{getRequest}) || api.lastWrite != nil ||
			api.post["body_md"] != before || !reflect.DeepEqual(api.post["tags"], tags) {
			t.Fatalf("stale %v: exit=%d requests=%v stderr=%s post=%v", args, code, api.requests, stderr.String(), api.post)
		}

		api.requests = nil
		stderr.Reset()
		code = run(append(args, fmt.Sprintf("--expected-revision=%d", revision)), &out, &stderr)
		body := strings.Join(blocks, "\n\n")
		want := map[string]any{
			"body_md": body, "message": message,
			"original_revision": map[string]any{"body_md": before, "number": float64(revision), "user": "editor"},
		}
		var got struct {
			ID       string `json:"timestamp_id"`
			Revision int    `json:"revision_number"`
		}
		if code != 0 || stderr.Len() != 0 || json.Unmarshal([]byte(out.String()), &got) != nil ||
			got.ID != target || got.Revision != revision+1 || !slices.Equal(api.requests, []string{getRequest, updateRequest}) ||
			!reflect.DeepEqual(api.lastWrite, want) || api.post["body_md"] != body || !reflect.DeepEqual(api.post["tags"], tags) {
			t.Fatalf("%v: exit=%d requests=%v stdout=%s stderr=%s patch=%v, want %v", args, code, api.requests, out.String(), stderr.String(), api.lastWrite, want)
		}
	})
}
