package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// 指定したタグ以外の順序や本文を保ち、タグ集合が変わるときだけリビジョンを進める。
func TestTagOperationsProperty(t *testing.T) {
	api := setupCLI(t)
	t.Setenv("ESA_SCRATCHPAD_ALLOWED_TAGS", `[{"name":"卓球"},{"name":"記録"}]`)
	names := rapid.SampledFrom([]string{"卓球", "記録", "月曜日", "卓球部", "観戦🏓", "日報"})
	initial := rapid.SliceOfNDistinct(names, 0, 6, rapid.ID[string])
	body := entryBlock(entryID, "観戦メモ\n![写真](photo.jpg)")
	rapid.Check(t, func(t *rapid.T) {
		tags := initial.Draw(t, "tags")
		rev := rapid.IntRange(1, 1000).Draw(t, "revision")
		*api = fakeESA{post: dailyPost(body, tags...)}
		api.post["revision_number"] = rev
		action := rapid.SampledFrom([]string{"list-tags", "add-tag", "remove-tag"}).Draw(t, "action")
		args := []string{action, "-p", "729", "--json"}
		want := slices.Clone(tags)
		missing := false
		if action != "list-tags" {
			tag := rapid.SampledFrom([]string{"卓球", "記録"}).Draw(t, "target")
			args = append(args, "--tag", tag)
			if action == "remove-tag" {
				want = slices.DeleteFunc(want, func(s string) bool { return s == tag })
				missing = len(want) == len(tags)
			} else if !slices.Contains(tags, tag) {
				want = append(want, tag)
			}
		}
		requests := []string{getRequest}
		if len(want) != len(tags) {
			requests = append(requests, updateRequest)
			rev++
		}
		var out, stderr strings.Builder
		code := run(args, &out, &stderr)
		if !slices.Equal(api.requests, requests) || api.post["body_md"] != body || api.post["revision_number"] != rev {
			t.Fatalf("%v: requests=%v post=%v, want %v revision %d", args, api.requests, api.post, requests, rev)
		}
		if len(want) != len(tags) {
			stored, _ := json.Marshal(api.post["tags"])
			expected, _ := json.Marshal(want)
			if string(stored) != string(expected) {
				t.Fatalf("%v: saved tags %s, want %s", args, stored, expected)
			}
		}
		if missing {
			if code != 1 || out.Len() != 0 || !json.Valid([]byte(stderr.String())) {
				t.Fatalf("missing tag: exit %d stdout=%q stderr=%q", code, out.String(), stderr.String())
			}
			return
		}
		var got struct {
			Success  bool
			Tags     []string
			Revision int `json:"revision_number"`
		}
		if code != 0 || stderr.Len() != 0 || json.Unmarshal([]byte(out.String()), &got) != nil ||
			!got.Success || got.Tags == nil || !slices.Equal(got.Tags, want) || got.Revision != rev {
			t.Fatalf("%v: exit %d stdout=%q stderr=%q, want tags %v revision %d", args, code, out.String(), stderr.String(), want, rev)
		}
	})
}
