package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// 同じ時刻を指定し続けても、識別行ごとに最初のIDとリンクが保たれる。
// 本文を検索する実装とは独立に、作成順と識別行の対応で記事全体を組み立てる。
func TestUpsertSequenceProperty(t *testing.T) {
	api := setupCLI(t)
	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	// 番号指定では、別の記事を指す日付インデックスに影響されない。
	const otherDay = "日報/ラクガキ帳/2024/02/29"
	index := postIndex{"demo": {otherDay: {Number: 728}}}
	if err := index.save(dir, "demo", category, postRef{Number: 729}); err != nil {
		t.Fatal(err)
	}
	keys := rapid.SampledFrom([]string{"記録ID: A", "記録ID: A1", "記録ID: a"})
	formats := rapid.SampledFrom([]string{"%s\n予定", "結果\n%s", "観戦\n%s\n詳細🏓"})
	rapid.Check(t, func(t *rapid.T) {
		initial := entryBlock(entryID, "手動のメモ\n記録ID: A12")
		byNumber := rapid.Bool().Draw(t, "by number")
		target, path := []string{"-d", day}, category
		tag := rapid.SampledFrom([]string{"記録", "月曜日"}).Draw(t, "tag")
		if byNumber {
			target, path, tag = []string{"--post-number", "729"}, otherDay, "手動"
		}
		*api = fakeESA{post: dailyPost(initial, tag)}
		api.post["category"] = path
		blocks := []string{initial}
		body := initial
		slots := map[string]int{}
		revision := 1
		steps := rapid.IntRange(2, 7).Draw(t, "steps")
		var key, text string
		for step := 0; step <= steps; step++ {
			// 最後は必ず同じ入力で再実行する。
			if step < steps {
				key = keys.Draw(t, "key")
				text = fmt.Sprintf(formats.Draw(t, "format"), key)
			}
			args := append([]string{"upsert", "-t", entryID, "--match-line", key, "--text", text, "--json"}, target...)
			// 同じ本文を再送しても、古い版を指定した場合は unchanged として成功させない。
			if byNumber && step == steps {
				api.requests, api.lastWrite = nil, nil
				var out, stderr strings.Builder
				code := run(append(args, fmt.Sprintf("--expected-revision=%d", revision-1)), &out, &stderr)
				if code != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), "最新版") ||
					!slices.Equal(api.requests, []string{getRequest}) || api.lastWrite != nil {
					t.Fatalf("stale upsert: exit=%d stderr=%s requests=%v", code, stderr.String(), api.requests)
				}
			}
			if byNumber && rapid.Bool().Draw(t, "with revision") {
				args = append(args, fmt.Sprintf("--expected-revision=%d", revision))
			}
			slot, found := slots[key]
			operation := "updated"
			if !found {
				operation = "created"
				slot = len(blocks)
				slots[key] = slot
				blocks = append(blocks, "")
			}
			id := fmt.Sprintf("153000%06d", 123456+slot)
			block := entryBlock(id, text)
			requests := []string{getRequest}
			if blocks[slot] == block {
				operation = "unchanged"
			} else {
				blocks[slot] = block
				revision++
				requests = append(requests, updateRequest)
			}

			api.requests, api.lastWrite = nil, nil
			var out, stderr strings.Builder
			code := run(args, &out, &stderr)
			var got struct {
				Action, Operation string
				ID                string `json:"timestamp_id"`
				URL               string `json:"entry_url"`
				Revision          int    `json:"revision_number"`
			}
			if code != 0 || stderr.Len() != 0 || json.Unmarshal([]byte(out.String()), &got) != nil ||
				got.Action != "upsert" || got.Operation != operation || got.ID != id || got.URL != testURL+"#"+id ||
				got.Revision != revision || !slices.Equal(api.requests, requests) {
				t.Fatalf("%v: exit=%d stdout=%s stderr=%s requests=%v, want %s ID=%s revision=%d requests=%v",
					args, code, out.String(), stderr.String(), api.requests, operation, id, revision, requests)
			}
			if operation != "unchanged" {
				checkDailyEntryPatch(t, api.lastWrite, body, revision-1)
			} else if api.lastWrite != nil {
				t.Fatalf("unchanged upsert wrote %v", api.lastWrite)
			}
			newestFirst := slices.Clone(blocks)
			slices.Reverse(newestFirst)
			body = strings.Join(newestFirst, "\n\n")
			tags, _ := api.post["tags"].([]string)
			if api.post["body_md"] != body || !slices.Equal(tags, []string{tag}) {
				t.Fatalf("step %d: body=%q tags=%v, want %q [%s]", step, api.post["body_md"], api.post["tags"], body, tag)
			}
		}
	})
}
