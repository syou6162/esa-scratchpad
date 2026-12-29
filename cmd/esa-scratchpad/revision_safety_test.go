package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func scopedRevisionReply(t *testing.T, number int, path, body string) string {
	t.Helper()
	rev := map[string]any{
		"number": number, "body_md": body, "diff": "非公開の差分",
		"updated_at": "2026-05-18T12:00:00Z",
	}
	if path != "" {
		rev["category"] = path
	}
	raw, err := json.Marshal(map[string]any{"revision": rev})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRevisionRejectsForeignPost(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("非公開の現行本文")
	api.post["category"] = "日報/ラクガキ帳-old/2026/05/18"
	api.post["revision_number"] = 8
	checkJSONError(t, "カテゴリ", 0, "list-revisions", "-p", "729")
	checkJSONError(t, "カテゴリ", 0, "get-revision", "-p", "729", "-r", "7")
	api.wantRequests(t, getRequest, getRequest)
}

func TestRevisionRejectsForeignVersion(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("現行本文")
	api.post["revision_number"] = 8
	for _, path := range []string{"日報/ラクガキ帳/2026/05/17", ""} {
		api.revisionBody = scopedRevisionReply(t, 7, path, "非公開の旧本文")
		api.requests = nil
		_, stderr := invoke(t, 1, "get-revision", "-p", "729", "-r", "7", "--json")
		api.wantRequests(t, getRequest, revisionRequest)
		if !json.Valid([]byte(stderr)) || !strings.Contains(stderr, "カテゴリ") || strings.Contains(stderr, "非公開") {
			t.Fatalf("category %q: stderr=%q", path, stderr)
		}
	}
}

// 差分には前版の削除行が含まれる。前版の所属を確認できない場合は対象版の本文だけを返す。
func TestRevisionOmitUnsafeDiff(t *testing.T) {
	reads := []string{getRequest, revisionRequest, previousRevisionRequest}
	for _, tc := range []struct {
		name     string
		number   int
		previous string
		requests []string
	}{
		{"previous 404", 7, "", reads},
		{"other day", 7, scopedRevisionReply(t, 6, "日報/ラクガキ帳/2026/05/17", "非公開の前版"), reads},
		{"first version", 1, "", []string{getRequest, firstRevisionRequest}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupCLI(t)
			api.post = dailyPost("現行本文")
			api.post["revision_number"] = 8
			api.revisionBody = scopedRevisionReply(t, tc.number, category, "対象版の本文")
			api.previousBody = tc.previous
			args := []string{"get-revision", "-p", "729", "-r", strconv.Itoa(tc.number)}
			out, stderr := invoke(t, 0, append(args, "--json")...)
			api.wantRequests(t, tc.requests...)
			var got struct {
				Body    string  `json:"body"`
				Diff    *string `json:"diff"`
				Omitted bool    `json:"diff_omitted"`
			}
			if json.Unmarshal([]byte(out), &got) != nil || got.Body != "対象版の本文" ||
				got.Diff == nil || *got.Diff != "" || !got.Omitted || strings.Contains(out+stderr, "非公開") {
				t.Fatalf("stdout=%q stderr=%q", out, stderr)
			}
			api.requests = nil
			out, stderr = invoke(t, 0, args...)
			api.wantRequests(t, tc.requests...)
			if !strings.Contains(out, "対象版の本文") || !strings.Contains(out, "差分") ||
				!strings.Contains(out, "省略") || strings.Contains(out+stderr, "非公開") {
				t.Fatalf("stdout=%q stderr=%q", out, stderr)
			}
		})
	}
}

func TestRevisionInvalidPreviousResponse(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("現行本文")
	api.post["revision_number"] = 8
	api.revisionBody = scopedRevisionReply(t, 7, category, "対象版の本文")
	api.previousBody = "{"
	_, stderr := invoke(t, 1, "get-revision", "-p", "729", "-r", "7", "--json")
	api.wantRequests(t, getRequest, revisionRequest, previousRevisionRequest)
	if !json.Valid([]byte(stderr)) || strings.Contains(stderr, "非公開") {
		t.Fatalf("stderr=%q", stderr)
	}
}
