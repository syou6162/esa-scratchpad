package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

const allowedTagsEnv = "ESA_SCRATCHPAD_ALLOWED_TAGS"
const exampleTags = `[{"name":"卓球","description":"練習や観戦の記録"},{"name":"読書"}]`

func TestAllowedTagsOffline(t *testing.T) {
	setupNoRequests(t)
	for _, name := range []string{allowedTagsEnv, "ESA_TEAM_NAME", "ESA_SCRATCHPAD_ACCESS_TOKEN", "ESA_CATEGORY_PREFIX", "HOME", "USERPROFILE", "XDG_STATE_HOME"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		out, stderr := invoke(t, 0, "list-allowed-tags", "--json")
		var got, expected map[string]any
		if json.Unmarshal([]byte(out), &got) != nil || json.Unmarshal([]byte(`{"action":"list-allowed-tags","success":true,"allowed_tags":`+want+`}`), &expected) != nil || !reflect.DeepEqual(got, expected) || stderr != "" {
			t.Fatalf("got %s stderr=%q, want allowed_tags=%s", out, stderr, want)
		}
	}
	check("[]")
	out, _ := invoke(t, 0, "list-allowed-tags")
	if !strings.Contains(out, "ありません") {
		t.Fatal(out)
	}
	t.Setenv(allowedTagsEnv, "[]")
	check("[]")
	t.Setenv(allowedTagsEnv, exampleTags)
	check(exampleTags)
	out, _ = invoke(t, 0, "list-allowed-tags")
	if !strings.Contains(out, "卓球") || !strings.Contains(out, "練習や観戦の記録") || !strings.Contains(out, "読書") {
		t.Fatal(out)
	}
}

func TestAllowedTagsRejectInvalidUTF8(t *testing.T) {
	// encoding/json が壊れた文字を置換して別名のタグを許可するのを防ぐ。
	if _, err := parseAllowedTags("[{\"name\":\"\xff\"}]"); err == nil {
		t.Fatal("accepted an invalid UTF-8 tag")
	}
}

func TestInvalidAllowedTags(t *testing.T) {
	setupNoRequests(t)
	for _, value := range []string{
		`[["name","卓球"]]`, "null", "{}", "[", "[] []", "[] junk", `[{}]`, `["卓球"]`, `[{"name":"卓球","typo":0}]`,
		`[{"name":"読書","name":"卓球"}]`, `[{"name":"読書","Name":"卓球"}]`,
		`[{"name":"卓球","description":null}]`, `[{"name":"卓球","description":"a","description":"b"}]`,
		`[{"name":""}]`, `[{"name":" 前"}]`, `[{"name":"後 " }]`, `[{"name":"複\n数"}]`,
		`[{"name":"卓球"},{"name":"卓球"}]`, `[{"name":"月曜日"}]`,
		`[{"name":"卓球","description":" 観戦"}]`, `[{"name":"卓球","description":"練習\t観戦"}]`,
	} {
		t.Setenv(allowedTagsEnv, value)
		checkJSONError(t, allowedTagsEnv, 0, "list-allowed-tags")
		checkJSONError(t, allowedTagsEnv, 0, "add-tag", "--tag", "卓球")
	}
}

func TestTagNotAllowedBeforeLookup(t *testing.T) {
	setupNoRequests(t)
	t.Setenv(allowedTagsEnv, "[]")
	checkJSONError(t, "許可", 0, "add-tag", "--tag", "卓球")
	t.Setenv(allowedTagsEnv, exampleTags)
	for _, action := range []string{"add-tag", "remove-tag"} {
		for _, tag := range []string{"卓球部", "卓", "月曜日", "", " 卓球", "卓球 ", "卓\x1b球"} {
			checkJSONError(t, "タグ", 0, action, "-p", "729", "--tag="+tag)
		}
	}
}

func TestTagLifecycle(t *testing.T) {
	api := setupCLI(t)
	t.Setenv(allowedTagsEnv, exampleTags)
	const body = "書きかけの記事も再構成しない"
	api.post = dailyPost(body, "月曜日", "手動")
	args := []string{"-p", "729", "--json"}
	for _, tc := range []struct {
		action   string
		changed  bool
		revision int
		tags     []any
		message  string
	}{
		{"list-tags", false, 1, []any{"月曜日", "手動"}, ""},
		{"add-tag", true, 2, []any{"月曜日", "手動", "卓球"}, "タグ更新: 卓球を追加"},
		{"add-tag", false, 2, []any{"月曜日", "手動", "卓球"}, ""},
		{"remove-tag", true, 3, []any{"月曜日", "手動"}, "タグ更新: 卓球を削除"},
	} {
		api.requests, api.lastWrite = nil, nil
		want := map[string]any{"action": tc.action, "success": true, "post_number": float64(729), "post_url": testURL, "revision_number": float64(tc.revision), "tags": tc.tags}
		cmd := append([]string{tc.action}, args...)
		if tc.action != "list-tags" {
			cmd = append(cmd, "--tag", "卓球")
			want["changed"] = tc.changed
		}
		out, stderr := invoke(t, 0, cmd...)
		var got map[string]any
		if json.Unmarshal([]byte(out), &got) != nil || !reflect.DeepEqual(got, want) || stderr != "" {
			t.Fatalf("%v: stdout=%q stderr=%q, want %#v", cmd, out, stderr, want)
		}
		if tc.changed {
			api.wantRequests(t, getRequest, updateRequest)
			if !reflect.DeepEqual(api.lastWrite, map[string]any{"tags": tc.tags, "message": tc.message}) {
				t.Fatalf("unexpected PATCH: %#v", api.lastWrite)
			}
		} else {
			api.wantRequests(t, getRequest)
		}
		if api.post["body_md"] != body || api.post["name"] != "既存のメモ" {
			t.Fatalf("changed post: %#v", api.post)
		}
	}
	api.requests = nil
	checkJSONError(t, "見つかりません", 0, "remove-tag", "-p", "729", "--tag", "卓球")
	api.wantRequests(t, getRequest)
}

func TestTagPlainAndEmpty(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("")
	t.Setenv(allowedTagsEnv, "invalid")
	out, _ := invoke(t, 0, "list-tags", "-p", "729", "--json")
	if !strings.Contains(out, `"tags": []`) {
		t.Fatal(out)
	}
	out, _ = invoke(t, 0, "list-tags", "-p", "729")
	if !strings.Contains(out, "ありません") || !strings.Contains(out, testURL) {
		t.Fatal(out)
	}
	t.Setenv(allowedTagsEnv, exampleTags)
	for _, step := range []struct{ action, want string }{{"add-tag", "追加"}, {"add-tag", "既に"}, {"remove-tag", "削除"}} {
		out, _ := invoke(t, 0, step.action, "-p", "729", "--tag", "読書")
		if !strings.Contains(out, step.want) || !strings.Contains(out, testURL) {
			t.Fatal(out)
		}
	}
	if !reflect.DeepEqual(api.lastWrite["tags"], []any{}) {
		t.Fatal(api.lastWrite)
	}
	api.post = dailyPost("", "観戦\x1b[2J", "記録")
	out, _ = invoke(t, 0, "list-tags", "-p", "729")
	if strings.Contains(out, "\x1b") || !strings.Contains(out, "記録") {
		t.Fatal(out)
	}
}

func TestTagUpdateFailure(t *testing.T) {
	api := setupCLI(t)
	t.Setenv(allowedTagsEnv, exampleTags)
	api.post = dailyPost("", "手動")
	api.writeStatus = 403
	checkJSONError(t, "タグ更新", 0, "add-tag", "--tag", "読書", "-p", "729")
	api.wantRequests(t, getRequest, updateRequest)
}

func TestTagUpdateResponse(t *testing.T) {
	api := setupCLI(t)
	t.Setenv(allowedTagsEnv, exampleTags)
	api.post = dailyPost("", "手動")
	api.updateBody = `{"number":729,"url":"https://demo.esa.io/posts/729?rev=42","revision_number":42,"tags":["読書","手動"]}`
	out, _ := invoke(t, 0, "add-tag", "-p", "729", "--tag", "読書", "--json")
	var got struct {
		Tags     []string
		Revision int    `json:"revision_number"`
		URL      string `json:"post_url"`
	}
	if json.Unmarshal([]byte(out), &got) != nil || got.Revision != 42 || got.URL != testURL+"?rev=42" ||
		!reflect.DeepEqual(got.Tags, []string{"読書", "手動"}) {
		t.Fatal(out)
	}
	api.updateBody = `{"number":730,"revision_number":5,"tags":[]}`
	checkJSONError(t, "記事番号", 0, "remove-tag", "--tag", "読書", "-p", "729")
	api.wantRequests(t, getRequest, updateRequest, getRequest, updateRequest)
}

func TestTagConcurrentUpdateWarning(t *testing.T) {
	api := setupCLI(t)
	t.Setenv(allowedTagsEnv, exampleTags)
	for _, tc := range []struct {
		before, after int
		warn          bool
	}{
		{7, 8, false},
		{7, 9, true},
		{0, 9, false},
	} {
		api.requests = nil
		api.post = dailyPost("", "手動")
		api.post["revision_number"] = tc.before
		// 別経路の書き込みで、GETからPATCHの応答までに版が飛ぶケース。
		resp := dailyPost("", "手動", "読書")
		resp["revision_number"] = tc.after
		raw, err := json.Marshal(resp)
		if err != nil {
			t.Fatal(err)
		}
		api.updateBody = string(raw)
		out, warning := invoke(t, 0, "add-tag", "-p", "729", "--tag", "読書", "--json")
		api.wantRequests(t, getRequest, updateRequest)
		if !json.Valid([]byte(out)) || !strings.Contains(out, `"changed": true`) {
			t.Fatalf("%+v: stdout=%q", tc, out)
		}
		if tc.warn {
			if !strings.Contains(warning, "7 から 9") || !strings.Contains(warning, "履歴") {
				t.Fatalf("expected revision warning, got %q", warning)
			}
		} else if warning != "" {
			t.Fatalf("%+v: unexpected warning %q", tc, warning)
		}
	}
}

func TestTagEncodingBoundaries(t *testing.T) {
	for _, raw := range []string{`\`, `\u000`, `\u00ZZ`, `\uD800\uDC0`, `\uD800\uZZZZ`, `\uD80012dc00`} {
		if validTagEncoding(raw) {
			t.Errorf("invalid escape %q accepted", raw)
		}
	}
	for _, raw := range []string{`\u1234`, `\uD800\uDC00`, `\udbff\udfff`, `\\ud800`} {
		if !validTagEncoding(raw) {
			t.Errorf("valid escape %q rejected", raw)
		}
	}
}

func TestAllowedTagUnicodeEscapes(t *testing.T) {
	setupNoRequests(t)
	for _, raw := range []string{
		`[{"name":"卓\ud800球"}]`, `[{"name":"\udc00"}]`, `[{"name":"\uDBFF\uD800"}]`,
		`[{"name":"\uDC00\uD800"}]`, `[{"name":"\uD800\u0041"}]`, `[{"name":"卓球","description":"\uDFFF"}]`,
		`[{"name":"\\\ud800"}]`, `[{"name":"\ud800\\udc00"}]`, `[{"name":"\ud800"}]`,
	} {
		t.Setenv(allowedTagsEnv, raw)
		checkJSONError(t, allowedTagsEnv, 0, "list-allowed-tags")
		checkJSONError(t, allowedTagsEnv, 0, "remove-tag", "--tag", "卓�球", "-p", "729")
	}
	t.Setenv(allowedTagsEnv, `[{"name":"\u5353\u7403\uD83c\uDFd3"},{"name":"\\ud800"},{"name":"\ufffd"}]`)
	out, _ := invoke(t, 0, "list-allowed-tags")
	if out != "卓球🏓\n\\ud800\n�\n" {
		t.Fatal(out)
	}
}
