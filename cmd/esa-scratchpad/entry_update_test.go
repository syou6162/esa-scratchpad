package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestEntryUpdateByNumber(t *testing.T) {
	api := setupCLI(t)
	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	// 番号指定では壊れた日付インデックスも参照・修復しない。
	path := filepath.Join(dir, "posts.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	const id = "000001000000"
	api.post = dailyPost(entryBlock(id, "旧メモ"), "手動")
	api.post["category"], api.post["wip"] = "別の帳面/2024/02/29", true
	args := []string{"-c", "別の帳面", "--post-number", "729", "--timestamp", id, "--json"}
	for _, step := range []struct {
		args          []string
		body, message string
		revision      int
	}{
		{[]string{"edit", "--expected-revision", "1", "--text", "修正後", "--change-reason", "内容訂正"}, entryBlock(id, "修正後"), "エントリ修正: 内容訂正", 2},
		{[]string{"delete", "--expected-revision=2", "--change-reason", "重複"}, "", "エントリ削除: 重複", 3},
	} {
		api.requests = nil
		out, stderr := invoke(t, 0, append(step.args, args...)...)
		api.wantRequests(t, getRequest, updateRequest)
		want := map[string]any{"action": step.args[0], "success": true, "timestamp_id": id, "post_number": float64(729), "revision_number": float64(step.revision), "post_url": testURL}
		if step.args[0] == "edit" {
			want["entry_url"] = testURL + "#" + id
		}
		var got map[string]any
		if stderr != "" || json.Unmarshal([]byte(out), &got) != nil || !reflect.DeepEqual(got, want) ||
			!reflect.DeepEqual(api.lastWrite, map[string]any{"body_md": step.body, "message": step.message}) ||
			api.post["wip"] != true || api.post["name"] != "既存のメモ" || api.post["body_md"] != step.body {
			t.Fatalf("%v: stdout=%s stderr=%s patch=%v post=%v", step.args, out, stderr, api.lastWrite, api.post)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{" {
		t.Fatalf("unexpected index: %q, %v", data, err)
	}
}

func TestEntryUpdateRejectsTarget(t *testing.T) {
	body := entryBlock(entryID, "元のメモ")
	for _, tc := range []struct {
		name, path, body, want string
		rev                    int
	}{
		{"missing post", category, "", "取得", 1},
		{"different prefix", "日報/ラクガキ帳-old/2026/05/18", body, "カテゴリ", 1},
		{"nested category", category + "/別", body, "カテゴリ", 1},
		{"invalid day", "日報/ラクガキ帳/2026/02/29", body, "カテゴリ", 1},
		{"unknown revision", category, body, "最新版", 0},
		{"absent target", category, entryBlock("180000000000", "別件"), "見つかりません", 1},
		{"duplicate ID", category, body + "\n\n" + body, "パース", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupCLI(t)
			if tc.body != "" {
				api.post = dailyPost(tc.body)
				api.post["category"], api.post["revision_number"] = tc.path, tc.rev
			}
			checkJSONError(t, tc.want, 0, "edit", "-p729", "-t", entryID, "--expected-revision=1", "--text", "修正")
			checkJSONError(t, tc.want, 0, "delete", "-p729", "-t", entryID, "--expected-revision=1")
			api.wantRequests(t, getRequest, getRequest)
		})
	}
}

func TestEntryUpdateResponse(t *testing.T) {
	api := setupCLI(t)
	args := []string{"delete", "-p729", "-t", entryID, "--expected-revision=1"}
	for _, tc := range []struct{ response, want string }{
		{`{"number":730,"revision_number":2}`, "記事番号"},
		{`{"number":729,"category":"別","revision_number":2}`, "カテゴリ"},
		{`{"number":729,"revision_number":1}`, "再送せず"},
		{`{"number":729}`, "再送せず"},
		{`{"number":729`, "再送せず"},
	} {
		*api = fakeESA{post: dailyPost(entryBlock(entryID, "記録")), updateBody: tc.response}
		checkJSONError(t, tc.want, 0, args...)
		api.wantRequests(t, getRequest, updateRequest)
	}
	*api = fakeESA{post: dailyPost(entryBlock(entryID, "記録")), writeStatus: 429}
	checkJSONError(t, "rate limit exceeded", 0, args...)
	api.wantRequests(t, getRequest, updateRequest)

	// 版の指定がない場合でも、別端末による更新の可能性は警告する。
	*api = fakeESA{post: dailyPost(entryBlock(entryID, "記録")), updateBody: `{"number":729,"revision_number":3,"url":"` + testURL + `"}`}
	out, warning := invoke(t, 0, "edit", "-p729", "-t", entryID, "--text", "更新", "--json")
	api.wantRequests(t, getRequest, updateRequest)
	if !json.Valid([]byte(out)) || !strings.Contains(warning, "本文") || !strings.Contains(warning, "1 から 3") || !strings.Contains(warning, "再送せず") {
		t.Fatalf("out=%s stderr=%s", out, warning)
	}
}

func TestEntryUpdateLostResponse(t *testing.T) {
	api := setupCLI(t)
	http.DefaultTransport = losePatchResponse{api}
	api.post = dailyPost(entryBlock(entryID, "記録"))
	checkJSONError(t, "list-revisions -p 729", 0, "delete", "-p729", "-t", entryID)
	api.wantRequests(t, getRequest, updateRequest)
	if api.post["body_md"] != "" || api.post["revision_number"] != 2 {
		t.Fatal(api.post)
	}
}
