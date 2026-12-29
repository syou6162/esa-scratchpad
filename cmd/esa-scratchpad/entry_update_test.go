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
	for _, tc := range []struct{ name, index string }{
		{"broken index", "{"},
		{"different post", `{"demo":{"別の帳面/2024/02/29":{"number":728}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkEntryUpdateByNumber(t, tc.index)
		})
	}
}

func checkEntryUpdateByNumber(t *testing.T, index string) {
	t.Helper()
	api := setupCLI(t)
	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	// 番号指定では日付インデックスを参照・修復しない。
	path := filepath.Join(dir, "posts.json")
	if err := os.WriteFile(path, []byte(index), 0o600); err != nil {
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
		{[]string{"add", "--text", "集計\n途中"}, entryBlock(id, "集計\n途中"), "エントリ追加", 4},
		{[]string{"upsert", "--match-line", "集計", "--text", "集計\n確定"}, entryBlock(id, "集計\n確定"), "エントリ修正", 5},
	} {
		api.requests = nil
		before := api.post["body_md"]
		out, stderr := invoke(t, 0, append(step.args, args...)...)
		api.wantRequests(t, getRequest, updateRequest)
		want := map[string]any{"action": step.args[0], "success": true, "timestamp_id": id, "post_number": float64(729), "revision_number": float64(step.revision), "post_url": testURL}
		if step.args[0] != "delete" {
			want["entry_url"] = testURL + "#" + id
		}
		if step.args[0] == "upsert" {
			want["operation"] = "updated"
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != index {
			t.Fatalf("%v: unexpected posts.json: %q, %v", step.args, data, err)
		}
		original := map[string]any{"body_md": before, "number": float64(step.revision - 1), "user": "editor"}
		var got map[string]any
		if stderr != "" || json.Unmarshal([]byte(out), &got) != nil || !reflect.DeepEqual(got, want) ||
			!reflect.DeepEqual(api.lastWrite, map[string]any{"body_md": step.body, "message": step.message, "original_revision": original}) ||
			api.post["wip"] != true || api.post["name"] != "既存のメモ" || api.post["body_md"] != step.body {
			t.Fatalf("%v: stdout=%s stderr=%s patch=%v post=%v", step.args, out, stderr, api.lastWrite, api.post)
		}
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

// 日付指定では記事の作成もできる2コマンドでも、番号指定の失敗時は検索に戻らない。
func TestEntryUpdateNoCreateByNumber(t *testing.T) {
	for _, args := range [][]string{
		{"add", "-p729", "--text", "追記"},
		{"upsert", "-p729", "--match-line", "集計", "--text", "集計"},
	} {
		t.Run(args[0], func(t *testing.T) {
			api := setupCLI(t)
			checkJSONError(t, "取得", 0, args...)
			api.post = dailyPost("")
			api.post["category"] = category + "/別"
			checkJSONError(t, "カテゴリ", 0, args...)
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
		{`{"number":729,"revision_number":2,"overlapped":true,"body_md":"編集中"}`, "競合"},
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

func TestEntryUpdateNeedsOriginalRevision(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost(entryBlock(entryID, "記録"))
	for _, rev := range []int{0, -1} {
		api.post["revision_number"] = rev
		checkJSONError(t, "リビジョン", 0, "delete", "-p729", "-t", entryID)
	}
	api.post["revision_number"] = 1
	api.post["updated_by"] = map[string]any{"name": "表示名のみ"}
	checkJSONError(t, "更新者", 0, "edit", "-p729", "-t", entryID, "--text", "変更")
	api.wantRequests(t, getRequest, getRequest, getRequest)
}

func TestEntryUpdateConcurrentMerge(t *testing.T) {
	// 手動で15時、18時、12時の順に並べた記事。CLIが12時を更新または19時を
	// 追加する間に、別端末が15時のメモを編集する。順序・改行・空行も保持する。
	const target, newID = "120000000000", "190000000000"
	const gap = "\r\n\r\n"
	block := func(id, text string) string {
		return strings.ReplaceAll(entryBlock(id, text), "\n", "\r\n")
	}
	other := block("150000000000", "古い内容\n続き") + "\r\n" + gap + block("180000000000", "そのまま")
	before := other + gap + block(target, "日次集計\n変更前")
	remoteEdit := func(body string) string {
		return strings.Replace(body, "古い内容", "別端末の修正", 1)
	}
	byDay := []string{searchRequest, getRequest, updateRequest}
	byNumber := []string{getRequest, updateRequest}
	for _, tc := range []struct {
		name     string
		args     []string
		body     string // CLIが送信する本文
		requests []string
	}{
		{"delete by number", []string{"delete", "-p729", "-t", target, "--expected-revision=9"}, other, byNumber},
		{"add by number", []string{"add", "-p729", "-t", newID, "--text", "追加"}, block(newID, "追加") + gap + before, byNumber},
		{"upsert by number", []string{"upsert", "-p729", "--expected-revision=9", "--match-line", "日次集計", "--text", "日次集計\n変更後"}, other + gap + block(target, "日次集計\n変更後"), byNumber},
		{"add", []string{"add", "-d", day, "-t", newID, "--text", "追加"}, block(newID, "追加") + gap + before, byDay},
		{"edit", []string{"edit", "-d", day, "-t", target, "--text", "変更後"}, other + gap + block(target, "変更後"), byDay},
		{"delete", []string{"delete", "-d", day, "-t", target}, other, byDay},
		{"upsert insert", []string{"upsert", "-d", day, "-t", newID, "--match-line", "別集計", "--text", "別集計"}, block(newID, "別集計") + gap + before, byDay},
		{"upsert update", []string{"upsert", "-d", day, "-t", newID, "--match-line", "日次集計", "--text", "日次集計\n変更後"}, other + gap + block(target, "日次集計\n変更後"), byDay},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupCLI(t)
			api.post = dailyPost(before, "旧タグ")
			api.post["revision_number"] = 9
			api.mergeBody = func(body string, original map[string]any) string {
				api.post["revision_number"] = 10
				api.post["body_md"] = remoteEdit(before)
				api.post["tags"] = []string{"別端末のタグ"}
				want := map[string]any{"body_md": before, "number": float64(9), "user": "editor"}
				if !reflect.DeepEqual(original, want) {
					t.Errorf("original_revision=%v, want %v", original, want)
					return body
				}
				return remoteEdit(body)
			}
			out, warning := invoke(t, 0, append(tc.args, "--json")...)
			api.wantRequests(t, tc.requests...)
			_, sentTags := api.lastWrite["tags"]
			if sentTags || !reflect.DeepEqual(api.post["tags"], []string{"別端末のタグ"}) ||
				api.lastWrite["body_md"] != tc.body || api.post["body_md"] != remoteEdit(tc.body) ||
				!strings.Contains(out, `"revision_number": 11`) || !strings.Contains(warning, "9 から 11") {
				t.Fatalf("out=%s warning=%s post=%v patch=%v", out, warning, api.post, api.lastWrite)
			}
		})
		t.Run(tc.name+" overlap", func(t *testing.T) {
			api := setupCLI(t)
			api.post = dailyPost(before, "月曜日")
			api.post["revision_number"] = 9
			api.updateBody = `{"number":729,"revision_number":11,"overlapped":true}`
			_, stderr := invoke(t, 1, append(tc.args, "--json")...)
			api.wantRequests(t, tc.requests...)
			if !json.Valid([]byte(stderr)) || !strings.Contains(stderr, "競合") || !strings.Contains(stderr, "再送せず") || !strings.Contains(stderr, "list-revisions") {
				t.Fatal(stderr)
			}
		})
	}
}
