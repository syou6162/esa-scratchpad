package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestGetPostFreshMarkdown(t *testing.T) {
	api := setupCLI(t)
	t.Setenv(allowedTagsEnv, "invalid")
	api.searchBody = searchSnapshot(t, dailyPost("検索に残る旧版"))
	block := entryBlock(entryID, "メモ")
	body := "前書き\r\n" + block + "\n\n" + block + "\n\x1b[2J"
	api.post = dailyPost(body, "タグ\u202e", "月曜日")
	api.post["revision_number"], api.post["name"], api.post["wip"] = 9, "題\x1b", true
	out, stderr := invoke(t, 0, "get-post", "-d", day)
	api.wantRequests(t, searchRequest, getRequest)
	want := "投稿 #729 (リビジョン 9): " + testURL + "\nカテゴリ: " + category + "\nWIP: true\nタイトル: 題�\nタグ: タグ�, 月曜日\n本文:\n前書き�\n" + block + "\n\n" + block + "\n�[2J\n"
	if out != want || stderr != "" {
		t.Fatalf("output=%q, stderr=%q", out, stderr)
	}
	out, _ = invoke(t, 0, "get-post", "-p729", "--json")
	var got struct{ Body, Title string }
	if json.Unmarshal([]byte(out), &got) != nil || got.Body != body || got.Title != "題\x1b" {
		t.Fatal(out)
	}
	api.post = dailyPost("")
	out, _ = invoke(t, 0, "get-post", "-p729")
	if !strings.Contains(out, "WIP: false") || !strings.HasSuffix(out, "本文:\n(本文なし)\n") {
		t.Fatal(out)
	}
	if files, err := os.ReadDir(os.Getenv("XDG_STATE_HOME")); err != nil || len(files) != 0 {
		t.Fatalf("read created local state: %v, %v", files, err)
	}
}

func TestPostMetadataLifecycle(t *testing.T) {
	api := setupCLI(t)
	t.Setenv(allowedTagsEnv, exampleTags)
	const body = "手書きの記録\r\n---\n"
	api.post = dailyPost(body, "月曜日", "手動", "読書")
	api.post["revision_number"] = 9
	for _, step := range []struct {
		args     []string
		revision int
		write    map[string]any
	}{
		{[]string{"rename", "--name", "散歩、卓球", "--change-reason", "話題を反映", "--expected-revision", "9"}, 10,
			map[string]any{"name": "散歩、卓球", "message": "タイトル変更: 話題を反映"}},
		{[]string{"add-tag", "--tag", "卓球", "--expected-revision=10"}, 11,
			map[string]any{"tags": []any{"月曜日", "手動", "読書", "卓球"}, "message": "タグ更新: 卓球を追加"}},
		{[]string{"remove-tag", "--tag", "読書", "--expected-revision=11"}, 12,
			map[string]any{"tags": []any{"月曜日", "手動", "卓球"}, "message": "タグ更新: 読書を削除"}},
	} {
		api.requests = nil
		out, stderr := invoke(t, 0, append(step.args, "-p729", "--json")...)
		api.wantRequests(t, getRequest, updateRequest)
		var got map[string]any
		if stderr != "" || json.Unmarshal([]byte(out), &got) != nil || got["action"] != step.args[0] ||
			got["revision_number"] != float64(step.revision) || got["post_number"] != float64(729) || got["post_url"] != testURL ||
			!reflect.DeepEqual(api.lastWrite, step.write) || api.post["body_md"] != body || api.post["name"] != "散歩、卓球" {
			t.Fatalf("%v: %s, stderr=%q, patch=%v, post=%v", step.args, out, stderr, api.lastWrite, api.post)
		}
	}
	api.requests = nil
	out, _ := invoke(t, 0, "add-tag", "-p729", "--tag", "卓球", "--expected-revision=12", "--json")
	if !strings.Contains(out, `"changed": false`) {
		t.Fatal(out)
	}
	checkJSONError(t, "最新版", 0, "add-tag", "-p729", "--tag", "卓球", "--expected-revision=11")
	api.wantRequests(t, getRequest, getRequest)
}

func TestPostMetadataInput(t *testing.T) {
	setupNoRequests(t)
	t.Setenv(allowedTagsEnv, exampleTags)
	for _, invalid := range []string{"", "0", "-1", "2.5", "18446744073709551616"} {
		checkJSONError(t, "正の整数", 0, "rename", "-p729", "--name", "題", "--expected-revision="+invalid)
		checkJSONError(t, "正の整数", 0, "add-tag", "-p729", "--tag", "卓球", "--expected-revision="+invalid)
	}
	checkJSONError(t, "タグ", 0, "remove-tag", "-p729", "--tag", "手動", "--expected-revision=1")
	checkJSONError(t, "記事番号", 0, "rename", "--post-number=0", "--name", "題", "--expected-revision=1")
}

func TestPostMetadataDraft(t *testing.T) {
	api := setupCLI(t)
	t.Setenv(allowedTagsEnv, exampleTags)
	api.post = dailyPost("下書き", "月曜日")
	api.post["wip"] = true
	for _, args := range [][]string{
		{"rename", "-p729", "--expected-revision=1", "--name", "題"},
		{"rename", "-d", day, "--name", "次の題"},
		{"add-tag", "-p729", "--expected-revision=3", "--tag", "卓球"},
	} {
		invoke(t, 0, args...)
		if _, sent := api.lastWrite["wip"]; sent || api.post["wip"] != true {
			t.Fatalf("%v: patch=%v, post=%v", args, api.lastWrite, api.post)
		}
	}
	api.wantRequests(t, getRequest, updateRequest, searchRequest, getRequest, updateRequest, getRequest, updateRequest)
}

type draftBeforeRename struct{ *fakeESA }

func (api draftBeforeRename) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodPatch {
		// GETの後、別の編集者が下書きに戻して本文を変更した。
		api.post["wip"], api.post["revision_number"], api.post["body_md"] = true, 10, "編集中"
	}
	return api.fakeESA.RoundTrip(req)
}

func TestRenamePreservesConcurrentDraft(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("公開中")
	api.post["revision_number"], api.post["wip"] = 9, false
	http.DefaultTransport = draftBeforeRename{api}
	out, warning := invoke(t, 0, "rename", "-p729", "--expected-revision=9", "--name", "新しい題", "--json")
	api.wantRequests(t, getRequest, updateRequest)
	if !reflect.DeepEqual(api.lastWrite, map[string]any{"name": "新しい題", "message": "タイトル変更"}) ||
		api.post["wip"] != true || api.post["body_md"] != "編集中" || api.post["revision_number"] != 11 ||
		!json.Valid([]byte(out)) || !strings.Contains(warning, "タイトル") || !strings.Contains(warning, "9 から 11") || !strings.Contains(warning, "再送せず") {
		t.Fatalf("patch=%v, post=%v, output=%s, warning=%q", api.lastWrite, api.post, out, warning)
	}
}

func TestPostMetadataMissingFields(t *testing.T) {
	api := setupCLI(t)
	t.Setenv(allowedTagsEnv, exampleTags)
	api.post = dailyPost("記録")
	delete(api.post, "revision_number")
	checkJSONError(t, "最新版", 0, "rename", "-p729", "--expected-revision=1", "--name", "題")
	api.post["revision_number"] = 1
	args := []string{"add-tag", "-p729", "--expected-revision=1", "--tag", "卓球"}
	checkJSONError(t, "タグ一覧", 0, args...)
	delete(api.post, "tags")
	checkJSONError(t, "タグ一覧", 0, args...)
	api.post["tags"] = []string{}
	invoke(t, 0, args...)
	api.wantRequests(t, getRequest, getRequest, getRequest, getRequest, updateRequest)
}

func TestPostMetadataResponse(t *testing.T) {
	api := setupCLI(t)
	args := []string{"rename", "-p729", "--name", "新しい題", "--expected-revision=9"}
	for _, tc := range []struct{ response, want string }{
		{`{"number":730,"revision_number":10}`, "記事番号"},
		{`{"number":729,"revision_number":10}{}`, "再送せず"},
		{`{"number":729,"revision_number":10`, "再送せず"},
		{`{"number":729,"revision_number":10,"category":"別の記事"}`, "カテゴリ"},
		{`{"number":729,"revision_number":9}`, "再送せず"},
		{`{"number":729}`, "再送せず"},
	} {
		api.requests = nil
		api.post = dailyPost("記録")
		api.post["revision_number"] = 9
		api.updateBody = tc.response
		checkJSONError(t, tc.want, 0, args...)
		api.wantRequests(t, getRequest, updateRequest)
	}
}

func TestRenameHTTPFailure(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
	}{
		{199, "status 199"},
		{300, "status 300"},
		{429, "rate limit exceeded"},
		{503, "status 503"},
	} {
		api := setupCLI(t)
		api.post = dailyPost("記録")
		api.writeStatus = tc.status
		checkJSONError(t, tc.want, 0, "rename", "-p729", "--name", "題")
		api.wantRequests(t, getRequest, updateRequest)
	}
}

type loseRenameResponse struct{ *fakeESA }

func (api loseRenameResponse) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := api.fakeESA.RoundTrip(req)
	if err == nil && req.Method == http.MethodPatch {
		resp.Body.Close()
		return nil, errors.New("lost response: " + testToken)
	}
	return resp, err
}

func TestRenameLostResponse(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("本文")
	http.DefaultTransport = loseRenameResponse{api}
	checkJSONError(t, "再送せず", 0, "rename", "-p729", "--name", "新しい題", "--expected-revision=1")
	api.wantRequests(t, getRequest, updateRequest)
	if api.post["name"] != "新しい題" || api.post["revision_number"] != 2 {
		t.Fatalf("unexpected post after lost response: %v", api.post)
	}
}
