package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestUpsertLifecycle(t *testing.T) {
	api := setupCLI(t)
	api.searchBody = `{"posts":[],"total_count":0}`
	const key = "記録ID: [abc].*"
	const original = "集計\n注文数は42件\n" + key
	const changed = key + "\n注文数は43件"
	path := filepath.Join(t.TempDir(), "report.md")
	if err := os.WriteFile(path, []byte(key+"\r\n注文数は43件\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(operation string, revision int, args ...string) {
		t.Helper()
		api.requests, api.lastWrite = nil, nil
		out, stderr := invoke(t, 0, append([]string{"upsert", "-d", day, "--match-line", key, "--json"}, args...)...)
		var got map[string]any
		want := map[string]any{
			"success": true, "action": "upsert", "operation": operation, "post_number": float64(729),
			"revision_number": float64(revision), "post_url": testURL, "timestamp_id": entryID, "entry_url": testURL + "#" + entryID,
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil || !reflect.DeepEqual(got, want) || stderr != "" {
			t.Fatalf("result=%s stderr=%q, want %v", out, stderr, want)
		}
	}
	check("created", 1, "-t", entryID, "--text", original, "--change-reason", "初回の集計")
	api.wantRequests(t, searchRequest, createRequest)
	if api.post["category"] != category || api.post["body_md"] != entryBlock(entryID, original) || api.lastWrite["message"] != "新規作成: 初回の集計" {
		t.Fatal(api.post)
	}
	check("updated", 2, "-t", "000000000000", "--text-file", path, "--change-reason", "再集計")
	api.wantRequests(t, getRequest, updateRequest)
	if api.post["body_md"] != entryBlock(entryID, changed) || api.lastWrite["message"] != "エントリ修正: 再集計" {
		t.Fatal(api.post)
	}
	check("unchanged", 2, "--text-file", path, "--change-reason", "別の理由")
	api.wantRequests(t, getRequest)
	check("unchanged", 2, "--text", strings.ReplaceAll(changed, "\n", "\r"))
	api.wantRequests(t, getRequest)
	if api.lastWrite != nil || api.post["body_md"] != entryBlock(entryID, changed) {
		t.Fatal(api.post)
	}
}

func TestUpsertExactLine(t *testing.T) {
	api := setupCLI(t)
	const key = "記録ID: A.*"
	const near = "記録ID: A.*1\n記録ID: A123\n記録ID: a.*\n 記録ID: A.*\n記録ID: A.* \n別の記録ID: A.*"
	const id = "153000123457"
	first := entryBlock(entryID, near)
	api.post = dailyPost(first, "記録", "月曜日")
	api.post["name"] = "残すタイトル"
	api.post["category"] = "日誌/2026/05/18"
	check := func(want, body string) {
		t.Helper()
		api.requests = nil
		out, stderr := invoke(t, 0, "upsert", "-d", day, "-c", "日誌", "-t", entryID, "--text", body, "--match-line", key)
		if !strings.Contains(out, want) || !strings.Contains(out, testURL+"#"+id) || stderr != "" {
			t.Fatalf("stdout=%s stderr=%q", out, stderr)
		}
		if api.post["body_md"] != entryBlock(id, body)+"\n\n"+first || api.post["name"] != "残すタイトル" ||
			!reflect.DeepEqual(api.post["tags"], []string{"記録", "月曜日"}) {
			t.Fatalf("post=%v", api.post)
		}
	}
	check("投稿しました", "本文\n"+key+"\n![画像](https://example.com/a.png)")
	api.wantRequests(t, searchRequest, getRequest, updateRequest)
	if api.lastWrite["message"] != "エントリ追加" {
		t.Fatal(api.lastWrite)
	}
	check("修正しました", "変更後\n"+key)
	api.wantRequests(t, getRequest, updateRequest)
	check("変更はありません", "変更後\n"+key)
	api.wantRequests(t, getRequest)
}

func TestUpsertDefaultJST(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		api := setupCLI(t)
		time.Sleep(15 * time.Hour)
		out, _ := invoke(t, 0, "upsert", "--match-line", "定例", "--text", "定例", "--json")
		if !strings.Contains(out, testURL+"#000000000000") || api.post["category"] != "日報/ラクガキ帳/2000/01/02" {
			t.Fatalf("post=%v stdout=%s", api.post, out)
		}
		api.wantRequests(t, searchRequest, createRequest)
	})
}

func TestUpsertInvalidInput(t *testing.T) {
	setupNoRequests(t)
	for _, args := range [][]string{
		{"upsert", "--text", "定例"},
		{"upsert", "--match-line", "--json", "--text", "定例"},
		{"upsert", "--match-line=A", "--match-line=B", "--text", "A"},
		{"upsert", "--match-line=A", "--image", "a.png", "--text", "A"},
		{"upsert", "--match-line=A", "--expected-revision=1", "--text", "A"},
		{"add", "--match-line=A", "--text", "A"},
		{"edit", "--match-line=A", "--text", "A", "-t", entryID},
	} {
		invoke(t, 2, args...)
	}
	for _, line := range []string{"", "  ", " 定例", "定例\t", "定\n例", "定\r例", "定\x1b例", "定\u202e例"} {
		checkJSONError(t, "--match-line", 0, "upsert", "--match-line", line, "--text", "先頭\n"+line+"\n末尾")
	}
	for _, text := range []string{"定例会", "定例\n定例", "定例\r\n内容\r\n定例"} {
		checkJSONError(t, "--match-line", 0, "upsert", "--match-line", "定例", "--text", text)
	}
	checkJSONError(t, "テキスト", 0, "upsert", "--match-line", "定例")
	checkJSONError(t, "同時", 0, "upsert", "--match-line", "定例", "--text", "定例", "--text-file", "file")
	checkJSONError(t, "タイムスタンプ", 0, "upsert", "--match-line", "定例", "--text", "定例", "-t", "240000000000")
	checkJSONError(t, "変更理由", 0, "upsert", "--match-line", "定例", "--text", "定例", "--change-reason=")
	checkJSONError(t, "バリデーションエラー", 1, "upsert", "--match-line", "定例", "--text", "定例\r# 見出し")
}

func TestUpsertAmbiguousOrMalformed(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"same entry", entryBlock(entryID, "定例\n内容\n定例"), "複数"},
		{"two entries", entryBlock(entryID, "定例") + "\n\n" + entryBlock("170000000000", "定例\n本文"), "複数"},
		{"broken", "メモ以外の本文", "本文パース"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupCLI(t)
			api.post = dailyPost(tc.body)
			checkJSONError(t, tc.want, 0, "upsert", "-d", day, "--match-line", "定例", "--text", "定例")
			api.wantRequests(t, searchRequest, getRequest)
			if api.post["body_md"] != tc.body {
				t.Fatal(api.post)
			}
		})
	}
}

func TestUpsertMergedTarget(t *testing.T) {
	const key = "日次集計"
	const otherID = "110000000000"
	for _, tc := range []struct{ name, merged string }{
		{"two entries", entryBlock("153000123457", key) + "\n\n" + entryBlock(otherID, key)},
		{"different entry", entryBlock(otherID, key)},
		{"missing", entryBlock(entryID, "手動")},
		{"malformed", "読み取れない本文"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupCLI(t)
			api.post = dailyPost(entryBlock(entryID, "手動"), "月曜日")
			api.mergeBody = func(string, map[string]any) string {
				api.post["revision_number"] = 2
				return tc.merged
			}
			checkJSONError(t, "再送せず", 0, "upsert", "-d", day, "-t", entryID, "--match-line", key, "--text", key)
			api.wantRequests(t, searchRequest, getRequest, updateRequest)
		})
	}
}

func TestUpsertUnchangedWithoutMergeBase(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost(entryBlock(entryID, "集計\n記録ID: A"), "月曜日")
	delete(api.post, "updated_by")
	args := []string{"upsert", "-d", day, "--match-line", "記録ID: A", "--text"}
	out, _ := invoke(t, 0, append(args, "集計\n記録ID: A", "--json")...)
	if !strings.Contains(out, `"operation": "unchanged"`) {
		t.Fatal(out)
	}
	checkJSONError(t, "更新者", 0, append(args, "再集計\n記録ID: A")...)
	api.wantRequests(t, searchRequest, getRequest, getRequest)
}
