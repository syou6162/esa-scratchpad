package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// 既存記事ではタグを送らず、直前の版をマージの基準にする。
func checkDailyEntryPatch(t *rapid.T, patch map[string]any, before string, revision int) {
	want := map[string]any{"body_md": before, "number": float64(revision), "user": "editor"}
	if _, sentTags := patch["tags"]; sentTags || !reflect.DeepEqual(patch["original_revision"], want) {
		t.Fatalf("patch=%v, want original_revision=%v without tags", patch, want)
	}
}

// コマンドを実行するたびに、IDと本文だけを持つ独立したモデルと記事全体を比較する。
// 同じ秒の狭い範囲からIDを選び、衝突や存在しないIDへの操作も繰り返し発生させる。
func TestEntrySequenceProperty(t *testing.T) {
	api := setupCLI(t)
	path := filepath.Join(os.Getenv("XDG_STATE_HOME"), "esa-scratchpad", "posts.json")
	rapid.Check(t, func(t *rapid.T) {
		*api = fakeESA{searchBody: `{"posts":[],"total_count":0}`}
		// 各試行を新規記事から始める。試行内では検索に一切反映しない。
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		model := map[int]string{}
		title := "ラクガキ帳"
		var body string
		revision := 0
		hour := rapid.IntRange(0, 23).Draw(t, "hour")
		id := func(slot int) string { return fmt.Sprintf("%02d3059%06d", hour, slot) }
		count := rapid.IntRange(2, 12).Draw(t, "operations")
		for step := 0; step < count; step++ {
			action := "add"
			if step > 0 {
				action = rapid.SampledFrom([]string{"add", "edit", "delete", "rename"}).Draw(t, "command")
			}
			slot := rapid.IntRange(0, 3).Draw(t, "slot")
			if (action == "edit" || action == "delete") && len(model) > 0 && rapid.Bool().Draw(t, "existing") {
				// 衝突時に自動採番されたIDも操作対象にする。
				slot = rapid.SampledFrom(slices.Sorted(maps.Keys(model))).Draw(t, "existing slot")
			}
			text := fmt.Sprintf("メモ%d", step) + rapid.SampledFrom([]string{"", "\n- 詳細", "\n・日本語🏓", "\n![写真](image.png)", "\n| A | B |\n|---|---|"}).Draw(t, "suffix")
			args := []string{action, "-d", day, "--json"}
			if action != "rename" {
				args = append(args, "-t", id(slot))
			}
			if action == "add" || action == "edit" {
				args = append(args, "--text", text)
			}
			_, exists := model[slot]
			missing := !exists && (action == "edit" || action == "delete")
			switch action {
			case "add":
				for model[slot] != "" {
					slot++
				}
				model[slot] = text
			case "edit":
				if exists {
					model[slot] = text
				}
			case "delete":
				delete(model, slot)
			case "rename":
				title = fmt.Sprintf("タイトル%d", step)
				args = append(args, "--name", title)
			}
			api.requests = nil
			var stdout, stderr strings.Builder
			code := run(args, &stdout, &stderr)
			if missing {
				if code != 1 || stdout.Len() != 0 || !slices.Equal(api.requests, []string{getRequest}) {
					t.Fatalf("missing %v: exit %d, requests %v", args, code, api.requests)
				}
			} else {
				read, op := getRequest, updateRequest
				if step == 0 {
					read, op = searchRequest, createRequest
				}
				if code != 0 || !slices.Equal(api.requests, []string{read, op}) {
					t.Fatalf("%v: exit %d, requests %v, err %s", args, code, api.requests, stderr.String())
				}
				if step > 0 && action != "rename" {
					checkDailyEntryPatch(t, api.lastWrite, body, revision)
				}
				revision++
				var response struct {
					ID string `json:"timestamp_id"`
				}
				if err := json.Unmarshal([]byte(stdout.String()), &response); err != nil {
					t.Fatal(err)
				}
				if action != "rename" && response.ID != id(slot) {
					t.Fatalf("returned %q, want %q", response.ID, id(slot))
				}
			}
			var blocks []string
			keys := slices.Sorted(maps.Keys(model))
			slices.Reverse(keys)
			for _, k := range keys {
				blocks = append(blocks, entryBlock(id(k), model[k]))
			}
			body = strings.Join(blocks, "\n\n")
			if api.post["body_md"] != body || api.post["name"] != title || api.post["revision_number"] != revision {
				t.Fatalf("step %d %v: got %v, want title=%q body=%q revision=%d", step, args, api.post, title, body, revision)
			}
		}
	})
}

func TestCreationWeekdayProperty(t *testing.T) {
	api := setupCLI(t)
	path := filepath.Join(os.Getenv("XDG_STATE_HOME"), "esa-scratchpad", "posts.json")
	rapid.Check(t, func(t *rapid.T) {
		*api = fakeESA{searchBody: `{"posts":[],"total_count":0}`}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		// 2024-01-01 は月曜日。新規作成する日付の曜日だけを付与する。
		days := []string{"月曜日", "火曜日", "水曜日", "木曜日", "金曜日", "土曜日", "日曜日"}
		offset := rapid.IntRange(0, 3660).Draw(t, "days from Monday")
		date := time.Date(2024, 1, 1+offset, 0, 0, 0, 0, time.UTC)
		action := rapid.SampledFrom([]string{"add", "upsert"}).Draw(t, "action")
		args := []string{action, "-d", date.Format(time.DateOnly), "--text", "記録"}
		if action == "upsert" {
			args = append(args, "--match-line", "記録")
		}
		var stdout, stderr strings.Builder
		code := run(args, &stdout, &stderr)
		if code != 0 || !slices.Equal(api.requests, []string{searchRequest, createRequest}) ||
			!reflect.DeepEqual(api.lastWrite["tags"], []any{days[offset%7]}) {
			t.Fatalf("%v: exit=%d requests=%v patch=%v stderr=%s", args, code, api.requests, api.lastWrite, stderr.String())
		}
	})
}
