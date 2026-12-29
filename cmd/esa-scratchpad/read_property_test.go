package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// 本文中の並び順によらず、一覧から選んだIDで同じメモとリンクを取得できる。
func TestListGetProperty(t *testing.T) {
	api := setupCLI(t)
	times := rapid.SliceOfNDistinct(rapid.Int64Range(0, 86_400_000_000-1), 1, 6, rapid.ID[int64])
	notes := rapid.SampledFrom([]string{"", "短文", "観戦🏓\n- 結果", "\n  詳細  \n続き", "![記録](photo.png)", "表\n| A | B |\n|---|---|"})
	type ref struct {
		ID   string `json:"timestamp_id"`
		Time string `json:"display_time"`
		URL  string `json:"entry_url"`
	}
	type item struct {
		ref
		Line string `json:"first_line"`
	}
	type response struct {
		ref
		Entries  []item
		Text     *string
		Revision int `json:"revision_number"`
	}
	rapid.Check(t, func(t *rapid.T) {
		var blocks []string
		var want []item
		texts := map[string]string{}
		for _, us := range times.Draw(t, "times") {
			clock := time.UnixMicro(us).UTC()
			id := clock.Format("150405") + fmt.Sprintf("%06d", us%1_000_000)
			text := notes.Draw(t, "text")
			blocks = append(blocks, entryBlock(id, text))
			texts[id] = text
			line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
			want = append(want, item{ref{id, clock.Format("15:04"), testURL + "#" + id}, strings.TrimSpace(line)})
		}
		slices.SortFunc(want, func(a, b item) int { return strings.Compare(b.ID, a.ID) })
		api.post = dailyPost(strings.Join(blocks, "\n\n"))
		revision := rapid.IntRange(1, 1000).Draw(t, "revision")
		api.post["revision_number"] = revision

		read := func(args ...string) response {
			api.requests = nil
			var out, stderr strings.Builder
			code := run(append(args, "--post-number", "729", "--json"), &out, &stderr)
			if code != 0 || stderr.Len() != 0 || !slices.Equal(api.requests, []string{getRequest}) {
				t.Fatalf("%v: exit %d, requests %v, stderr=%q", args, code, api.requests, stderr.String())
			}
			var got response
			if err := json.Unmarshal([]byte(out.String()), &got); err != nil || got.Revision != revision {
				t.Fatalf("want revision %d, got %s (%v)", revision, out.String(), err)
			}
			return got
		}
		list := read("list")
		if !slices.Equal(list.Entries, want) {
			t.Fatalf("list = %+v, want %+v", list.Entries, want)
		}
		chosen := rapid.SampledFrom(list.Entries).Draw(t, "selected")
		get := read("get", "-t", chosen.ID)
		if get.ref != chosen.ref || get.Text == nil {
			t.Fatalf("get = %+v, want %+v with text", get, chosen.ref)
		}
		if *get.Text != texts[chosen.ID] {
			t.Fatalf("get text = %q, want %q", *get.Text, texts[chosen.ID])
		}
	})
}
