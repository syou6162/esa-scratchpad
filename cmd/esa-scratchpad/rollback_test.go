package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func setupRollback(t *testing.T) *fakeESA {
	t.Helper()
	api := setupCLI(t)
	t.Setenv(allowedTagsEnv, exampleTags)
	api.post = dailyPost("現在の本文", "月曜日", "卓球")
	api.post["revision_number"] = 9
	api.post["wip"] = true
	api.revisionBody = `{"revision":{"number":7,"wip":false,"name":"以前のタイトル","category":"` + category + `",
		"tags":["読書","月曜日"],"body_md":"以前の本文","diff":"前版の差分"}}`
	api.updateBody = `{"number":729,"revision_number":10}`
	return api
}

func TestRollback(t *testing.T) {
	api := setupRollback(t)
	// 記事番号で対象が確定するので、検索や日付のキャッシュに依存しない。
	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "posts.json")
	if err := os.WriteFile(path, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	const reason = "  誤操作を取り消すため  "
	out, stderr := invoke(t, 0, "rollback", "--post-number", "729", "--revision-number", "7",
		"--expected-revision", "9", "--change-reason", reason, "--json")
	api.wantRequests(t, getRequest, revisionRequest, getRequest, rollbackRequest)
	if !reflect.DeepEqual(api.lastWrite, map[string]any{"message": "リビジョン 7 に復元: " + reason, "wip": true}) {
		t.Fatalf("unexpected rollback payload: %#v", api.lastWrite)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "broken" {
		t.Fatalf("index changed: %q, %v", data, err)
	}
	var got map[string]any
	want := map[string]any{
		"success": true, "action": "rollback", "post_number": float64(729), "post_url": testURL,
		"restored_from_revision_number": float64(7), "previous_revision_number": float64(9), "revision_number": float64(10),
	}
	if json.Unmarshal([]byte(out), &got) != nil || !reflect.DeepEqual(got, want) || stderr != "" {
		t.Fatalf("stdout=%s stderr=%q, want %v", out, stderr, want)
	}
}

func TestRollbackPlain(t *testing.T) {
	api := setupRollback(t)
	t.Setenv(allowedTagsEnv, "[]")
	api.post["wip"] = false
	api.revisionBody = strings.Replace(api.revisionBody, `"wip":false`, `"wip":true`, 1)
	api.post["tags"] = []string{}
	api.revisionBody = strings.Replace(api.revisionBody, `["読書","月曜日"]`, "[]", 1)
	api.updateBody = `{"number":729,"revision_number":10,"url":"` + testURL + `\u001b","category":"` + category + `"}`
	t.Setenv("ESA_CATEGORY_PREFIX", "別")
	out, stderr := invoke(t, 0, "rollback", "-p729", "-r7", "--expected-revision=9", "-c", "日報/ラクガキ帳")
	api.wantRequests(t, getRequest, revisionRequest, getRequest, rollbackRequest)
	const want = "✓ 投稿 #729 をリビジョン 7 の内容に復元しました (リビジョン 9 → 10)\n  投稿: " + testURL + "�\n"
	if out != want || stderr != "" || !reflect.DeepEqual(api.lastWrite, map[string]any{"message": "リビジョン 7 に復元", "wip": false}) {
		t.Fatalf("stdout=%q stderr=%q payload=%v", out, stderr, api.lastWrite)
	}
}

func TestRollbackInvalidInput(t *testing.T) {
	setupNoRequests(t)
	for _, args := range [][]string{
		{"rollback", "-r7", "--expected-revision=9"},
		{"rollback", "-p729", "--expected-revision=9"},
		{"rollback", "-p729", "-r7"},
		{"rollback", "-p729", "-r7", "--expected-revision", "--json"},
		{"rollback", "-p729", "-r7", "--expected-revision=9", "-d", day},
		{"rollback", "-p729", "-r7", "--expected-revision=9", "--expected-revision=10"},
		{"rollback", "-p729", "-r7", "--expected-revision=9", "--tag=卓球"},
		{"get-revision", "-p729", "-r7", "--expected-revision=9"},
		{"add", "--text=test", "--expected-revision=9"},
	} {
		invoke(t, 2, args...)
	}
	for _, n := range []string{"", "0", "-1", "1.1", "9223372036854775808"} {
		checkJSONError(t, "正の整数", 0, "rollback", "-p729", "--revision-number="+n, "--expected-revision=9")
		checkJSONError(t, "正の整数", 0, "rollback", "-p729", "-r7", "--expected-revision="+n)
		checkJSONError(t, "正の整数", 0, "rollback", "--post-number="+n, "-r7", "--expected-revision=9")
	}
	for _, n := range []string{"9", "10"} {
		checkJSONError(t, "最新版より前", 0, "rollback", "-p729", "-r", n, "--expected-revision=9")
	}
	checkJSONError(t, "変更理由", 0, "rollback", "-p729", "-r7", "--expected-revision=9", "--change-reason=")
}

func TestRollbackRefusesUnsafeTarget(t *testing.T) {
	args := []string{"rollback", "-p729", "-r7", "--expected-revision=9"}
	for _, tc := range []struct {
		name, want string
		change     func(*fakeESA)
	}{
		{"foreign post", "カテゴリ", func(api *fakeESA) { api.post["category"] = "別/" + category }},
		{"newer post", "最新版", func(api *fakeESA) { api.post["revision_number"] = 10 }},
		{"older post", "最新版", func(api *fakeESA) { api.post["revision_number"] = 8 }},
		{"missing post", "取得", func(api *fakeESA) { api.post = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupRollback(t)
			tc.change(api)
			checkJSONError(t, tc.want, 0, args...)
			api.wantRequests(t, getRequest)
		})
	}
	for _, tc := range []struct {
		name, want string
		change     func(*fakeESA)
	}{
		{"missing version", "見つかりません", func(api *fakeESA) { api.revisionBody = "" }},
		{"wrong number", "取得", func(api *fakeESA) {
			api.revisionBody = strings.Replace(api.revisionBody, `"number":7`, `"number":8`, 1)
		}},
		{"different day", "カテゴリ", func(api *fakeESA) {
			api.revisionBody = strings.Replace(api.revisionBody, category, "日報/ラクガキ帳/2026/05/17", 1)
		}},
		{"missing current tags", "タグを確認できない", func(api *fakeESA) {
			delete(api.post, "tags")
			api.revisionBody = strings.Replace(api.revisionBody, `["読書","月曜日"]`, "[]", 1)
		}},
		{"missing revision tags", "タグを確認できない", func(api *fakeESA) {
			api.post["tags"] = []string{}
			api.revisionBody = strings.Replace(api.revisionBody, `["読書","月曜日"]`, "null", 1)
		}},
		{"weekday change", "許可", func(api *fakeESA) { api.post["tags"] = []string{"火曜日"} }},
		{"forbidden removal", "許可", func(api *fakeESA) { api.post["tags"] = []string{"保護", "月曜日"} }},
		{"forbidden addition", "許可", func(api *fakeESA) { api.revisionBody = strings.Replace(api.revisionBody, "読書", "保護", 1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupRollback(t)
			tc.change(api)
			checkJSONError(t, tc.want, 0, args...)
			api.wantRequests(t, getRequest, revisionRequest)
		})
	}
	t.Run("invalid tag config", func(t *testing.T) {
		api := setupRollback(t)
		t.Setenv(allowedTagsEnv, "{")
		checkJSONError(t, allowedTagsEnv, 0, args...)
		api.wantRequests(t, getRequest, revisionRequest)
	})
}

// GETが終わった瞬間の別経路からの変更や、POST直後の応答喪失を再現する。
type rollbackTransport struct {
	*fakeESA
	afterRevision func()
	loseResponse  bool
}

func (api rollbackTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := api.fakeESA.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	switch req.Method + " " + req.URL.Path {
	case revisionRequest:
		if api.afterRevision != nil {
			api.afterRevision()
		}
	case rollbackRequest:
		if api.loseResponse {
			resp.Body.Close()
			return nil, errors.New("lost response")
		}
	}
	return resp, nil
}

func TestRollbackRechecksBeforeWrite(t *testing.T) {
	for field, value := range map[string]any{
		"revision_number": 10, "name": "別のタイトル", "body_md": "ブラウザから追記", "wip": false,
		"category": "日報/ラクガキ帳/2026/05/19", "tags": []string{"卓球", "月曜日"},
		"missing tags": nil, "not found": nil,
	} {
		t.Run(field, func(t *testing.T) {
			api := setupRollback(t)
			want := "確認中"
			http.DefaultTransport = rollbackTransport{fakeESA: api, afterRevision: func() {
				switch field {
				case "not found":
					api.post = nil
				case "missing tags":
					delete(api.post, "tags")
				default:
					api.post[field] = value
				}
			}}
			if field == "not found" {
				want = "取得"
			}
			checkJSONError(t, want, 0, "rollback", "-p729", "-r7", "--expected-revision=9")
			api.wantRequests(t, getRequest, revisionRequest, getRequest)
		})
	}
}

func TestRollbackUncertainResult(t *testing.T) {
	for name, body := range map[string]string{
		"server error": `{"error":"` + testToken + `"}`, "malformed": "{", "lost response": "",
		"wrong number":   `{"number":730,"revision_number":10}`,
		"wrong category": `{"number":729,"revision_number":10,"category":"別"}`,
		"same revision":  `{"number":729,"revision_number":9}`,
		"older revision": `{"number":729,"revision_number":8}`,
	} {
		t.Run(name, func(t *testing.T) {
			api := setupRollback(t)
			api.updateBody = body
			switch name {
			case "server error":
				api.writeStatus = 500
			case "lost response":
				http.DefaultTransport = rollbackTransport{fakeESA: api, loseResponse: true}
			}
			t.Setenv("ESA_CATEGORY_PREFIX", "別")
			_, stderr := invoke(t, 1, "rollback", "-c", "日報/ラクガキ帳", "-p729", "-r7", "--expected-revision=9", "--json")
			api.wantRequests(t, getRequest, revisionRequest, getRequest, rollbackRequest)
			if !json.Valid([]byte(stderr)) || !strings.Contains(stderr, "再送せず list-revisions -p 729") ||
				!strings.Contains(stderr, "-c を使った場合は同じ値") ||
				strings.Contains(stderr, "retryable") || (name == "server error") != strings.Contains(stderr, "HTTP 500") ||
				(name == "lost response" && strings.Contains(stderr, "HTTP")) {
				t.Fatal(stderr)
			}
		})
	}
}

func TestRollbackConcurrentUpdateWarning(t *testing.T) {
	api := setupRollback(t)
	api.updateBody = `{"number":729,"revision_number":11}`
	out, stderr := invoke(t, 0, "rollback", "-p729", "-r7", "--expected-revision=9", "--json")
	api.wantRequests(t, getRequest, revisionRequest, getRequest, rollbackRequest)
	if !json.Valid([]byte(out)) || !strings.Contains(out, `"revision_number": 11`) ||
		!strings.Contains(stderr, "9 から 11") || !strings.Contains(stderr, "再送せず") {
		t.Fatalf("stdout=%q stderr=%q", out, stderr)
	}
}
