package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// APIの並び順や更新時刻にかかわらず、版番号の降順で各版の要約だけを返す。
func TestListRevisionsProperty(t *testing.T) {
	api := setupCLI(t)
	numbers := rapid.SliceOfNDistinct(rapid.IntRange(1, 1000), 1, 7, rapid.ID[int])
	type summary struct {
		Number  int    `json:"revision_number"`
		Updated string `json:"updated_at"`
		Author  string `json:"updated_by"`
		Message string `json:"revision_message"`
	}
	rapid.Check(t, func(t *rapid.T) {
		ids := numbers.Draw(t, "revisions")
		var revisions []map[string]any
		var want []summary
		for i, id := range ids {
			author := fmt.Sprintf("user%d", id)
			message := fmt.Sprintf("修正理由%d", id)
			revisions = append(revisions, map[string]any{
				"number": id, "category": category, "name": "非公開タイトル", "body_md": "非公開本文", "diff": "非公開差分",
				"updated_at": fmt.Sprintf("2026-05-17T15:%02d:42Z", i),
				"created_by": map[string]string{"screen_name": author}, "message": message,
			})
			want = append(want, summary{id, fmt.Sprintf("2026-05-18 00:%02d JST", i), author, message})
		}
		slices.SortFunc(want, func(a, b summary) int { return b.Number - a.Number })
		raw, err := json.Marshal(map[string]any{"revisions": revisions})
		if err != nil {
			t.Fatal(err)
		}
		*api = fakeESA{post: dailyPost("非公開の現行本文"), revisionBody: string(raw)}
		api.post["revision_number"] = slices.Max(ids)
		var out, stderr strings.Builder
		code := run([]string{"list-revisions", "-p", "729", "--json"}, &out, &stderr)
		if code != 0 || stderr.Len() != 0 || !slices.Equal(api.requests, []string{getRequest, getRequest + "/revisions"}) {
			t.Fatalf("exit=%d, requests=%v, stderr=%q", code, api.requests, stderr.String())
		}
		var got struct{ Revisions []summary }
		if err := json.Unmarshal([]byte(out.String()), &got); err != nil ||
			!slices.Equal(got.Revisions, want) || strings.Contains(out.String(), "非公開") {
			t.Fatalf("got %s, want summaries %+v", out.String(), want)
		}
	})
}
