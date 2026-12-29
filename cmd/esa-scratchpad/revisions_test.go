package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

const revisionSeven = `{"number":7,"category":"` + category + `","name":"当時のタイトル","tags":["記録","月曜日"],
	"body_md":"# 見出し\n![写真](photo.png)\n","diff":"<del>訂正前</del>","updated_at":"2026-05-17T15:04:05.123Z",
	"created_by":{"screen_name":"demo"},"message":"時刻の訂正"}`

func checkRevisionJSON(t *testing.T, want map[string]any, args ...string) {
	t.Helper()
	out, stderr := invoke(t, 0, append(args, "--json")...)
	want["action"], want["success"] = args[0], true
	want["post_url"], want["post_number"] = testURL, float64(729)
	var got map[string]any
	if json.Unmarshal([]byte(out), &got) != nil || !reflect.DeepEqual(got, want) || stderr != "" {
		t.Fatalf("stdout=%s stderr=%q, want %v", out, stderr, want)
	}
}

func TestListRevisionsPage(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("メモ形式に合わない現行本文")
	api.post["revision_number"] = 10
	api.revisionBody = `{"revisions":[` + revisionSeven + `,
		{"number":8,"category":"別","body_md":"","message":"非公開"},
		{"number":9,"category":null,"body_md":"非公開"}],
		"page":2,"per_page":3,"total_count":10,"prev_page":1,"next_page":3}`
	checkRevisionJSON(t, map[string]any{
		"revision_number": float64(10), "omitted_count": float64(2),
		"page": float64(2), "per_page": float64(3), "total_count": float64(10),
		"prev_page": float64(1), "next_page": float64(3),
		"revisions": []any{map[string]any{"revision_number": float64(7), "updated_at": "2026-05-18 00:04 JST",
			"updated_by": "demo", "revision_message": "時刻の訂正"}},
	}, "list-revisions", "-d", day, "--page", "2", "--per-page", "3")
	api.wantRequests(t, searchRequest, getRequest, revisionsRequest)
	if api.revisionQuery != "page=2&per_page=3" {
		t.Fatal(api.revisionQuery)
	}
	if files, err := os.ReadDir(os.Getenv("XDG_STATE_HOME")); err != nil || len(files) != 0 {
		t.Fatalf("read created local state: %v, %v", files, err)
	}
	out, stderr := invoke(t, 0, "list-revisions", "-p", "729", "--page", "2", "--per-page", "3")
	const want = "投稿 #729 (リビジョン 10): " + testURL + "\n" +
		"7  2026-05-18 00:04 JST  demo  \"時刻の訂正\"\n" +
		"現在のカテゴリと一致しない版を2件省略しました\n前のページ: --page 1 --per-page 3\n次のページ: --page 3 --per-page 3\n"
	if out != want || stderr != "" {
		t.Fatalf("stdout=%q stderr=%q", out, stderr)
	}
}

func TestListRevisionsEmpty(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("")
	api.revisionBody = `{"revisions":[]}`
	checkRevisionJSON(t, map[string]any{
		"revision_number": float64(1), "revisions": []any{}, "prev_page": nil, "next_page": nil,
	}, "list-revisions", "-p729")
	if api.revisionQuery != "" {
		t.Fatal(api.revisionQuery)
	}
	out, _ := invoke(t, 0, "list-revisions", "-p729", "--per-page=100")
	if !strings.Contains(out, "表示できる履歴はありません") || api.revisionQuery != "per_page=100" {
		t.Fatalf("stdout=%q query=%q", out, api.revisionQuery)
	}
	api.revisionBody = `{"revisions":[],"next_page":2}`
	out, _ = invoke(t, 0, "list-revisions", "-p729")
	const want = "投稿 #729 (リビジョン 1): " + testURL + "\nこのページに表示できる履歴はありません\n次のページ: --page 2\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	api.wantRequests(t, getRequest, revisionsRequest, getRequest, revisionsRequest, getRequest, revisionsRequest)
}

func TestGetRevision(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("現在のメモ", "今日")
	api.post["revision_number"] = 10
	api.revisionBody = `{"revision":` + revisionSeven + `}`
	api.previousBody = scopedRevisionReply(t, 6, category, "前の本文")
	checkRevisionJSON(t, map[string]any{
		"revision_number": float64(7), "updated_at": "2026-05-18 00:04 JST",
		"updated_by": "demo", "revision_message": "時刻の訂正",
		"title": "当時のタイトル", "tags": []any{"記録", "月曜日"},
		"body": "# 見出し\n![写真](photo.png)\n", "diff": "<del>訂正前</del>",
	}, "get-revision", "--post-number", "729", "--revision-number", "7")
	api.wantRequests(t, getRequest, revisionRequest, previousRevisionRequest)
	api.requests = nil
	out, stderr := invoke(t, 0, "get-revision", "-r", "7", "-d", day)
	api.wantRequests(t, searchRequest, getRequest, revisionRequest, previousRevisionRequest)
	const want = "投稿 #729 (リビジョン 7): " + testURL + "\n7  2026-05-18 00:04 JST  demo  \"時刻の訂正\"\n" +
		"タイトル: 当時のタイトル\nタグ: 記録, 月曜日\n本文:\n# 見出し\n![写真](photo.png)\n\n差分:\n<del>訂正前</del>\n"
	if out != want || stderr != "" {
		t.Fatalf("stdout=%q stderr=%q", out, stderr)
	}
}

func TestGetRevisionEmptyDiff(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("今の本文", "今のタグ")
	api.post["revision_number"] = 7
	api.revisionBody = `{"revision":{"number":7,"category":"` + category + `","body_md":"","updated_at":"2026-05-18T01:00:00+09:00"}}`
	checkRevisionJSON(t, map[string]any{
		"revision_number": float64(7), "updated_at": "2026-05-18 01:00 JST", "updated_by": "",
		"revision_message": "", "title": "", "tags": []any{}, "body": "", "diff": "",
	}, "get-revision", "-p729", "-r7")
	out, _ := invoke(t, 0, "get-revision", "-p729", "-r7")
	if !strings.HasSuffix(out, "本文:\n(本文なし)\n") {
		t.Fatal(out)
	}
	api.wantRequests(t, getRequest, revisionRequest, getRequest, revisionRequest)
}

func TestRevisionTerminalText(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("")
	api.post["revision_number"] = 7
	api.previousBody = scopedRevisionReply(t, 6, category, "前の本文")
	api.revisionBody = `{"revision":{"number":7,"category":"` + category + `","name":"\u001b","tags":["\u009b"],
		"body_md":"\u001b","diff":"\u202e","updated_at":"2026-05-18T01:00:00Z",
		"created_by":{"screen_name":"\u001b"},"message":"\u001b\n2行目"}}`
	out, _ := invoke(t, 0, "get-revision", "-p729", "-r7")
	if strings.ContainsAny(out, "\x1b\u009b\u202e") || !strings.Contains(out, `\n2行目`) {
		t.Fatalf("unsafe terminal output %q", out)
	}
}

func TestRevisionInvalidNumbers(t *testing.T) {
	setupNoRequests(t)
	for _, n := range []string{"", "0", "-1", "+1", "0x10", "9223372036854775808"} {
		checkJSONError(t, "リビジョン番号", 0, "get-revision", "--revision-number="+n)
		checkJSONError(t, "ページ番号", 0, "list-revisions", "--page="+n)
		checkJSONError(t, "ページの件数", 0, "list-revisions", "--per-page="+n)
	}
	checkJSONError(t, "100", 0, "list-revisions", "--per-page=101")
}

func TestRevisionReadErrors(t *testing.T) {
	api := setupCLI(t)
	checkJSONError(t, "指定日付", 0, "list-revisions", "-d", day)
	checkJSONError(t, "指定日付", 0, "get-revision", "-d", day, "-r7")
	api.wantRequests(t, searchRequest, searchRequest)
	api.post = dailyPost("")
	api.post["revision_number"] = 9
	api.revisionStatus = 429
	checkJSONError(t, "rate limit", 0, "list-revisions", "-p729")
	checkJSONError(t, "rate limit", 0, "get-revision", "-p729", "-r7")
	api.revisionStatus = 0
	checkJSONError(t, "リビジョン 7 が見つかりません", 0, "get-revision", "-p729", "-r7")
	api.revisionBody = `{"revision":` + strings.Replace(revisionSeven, `"number":7`, `"number":6`, 1) + `}`
	checkJSONError(t, "リビジョン取得", 0, "get-revision", "-p729", "-r7")
	bad := strings.Replace(revisionSeven, "2026-05-17T15:04:05.123Z", testToken, 1)
	api.revisionBody = `{"revisions":[` + bad + `]}`
	checkJSONError(t, "更新日時", 0, "list-revisions", "-p729")
	api.revisionBody = `{"revision":` + bad + `}`
	checkJSONError(t, "更新日時", 0, "get-revision", "-p729", "-r7")
}
