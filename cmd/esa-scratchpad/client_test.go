package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestSelectDailyPost(t *testing.T) {
	for _, args := range [][]string{
		{"add", "--text", "新しいメモ"},
		{"edit", "-t", entryID, "--text", "修正"},
		{"delete", "-t", entryID},
		{"rename", "--name", "新しいタイトル"},
	} {
		// 部分一致検索なら先に返る子カテゴリが、完全一致の対象を隠さないこと。
		t.Run(args[0]+"/newer child", func(t *testing.T) {
			api := setupCLI(t)
			api.post = dailyPost(entryBlock(entryID, "対象"))
			api.newerChild = true
			invoke(t, 0, append(args, "-d", day)...)
			api.wantRequests(t, searchRequest, getRequest, updateRequest)
			if api.query != `on:"`+category+`"` {
				t.Errorf("query = %q", api.query)
			}
		})
		t.Run(args[0]+"/multiple posts in category", func(t *testing.T) {
			api := setupCLI(t)
			api.post = dailyPost(entryBlock(entryID, "別記事のメモ"))
			// per_page=1 のため、同じカテゴリの2記事のうち先頭だけが返る。
			body, err := json.Marshal(map[string]any{"total_count": 2, "posts": []any{api.post}})
			if err != nil {
				t.Fatal(err)
			}
			api.searchBody = string(body)
			checkJSONError(t, "複数の記事", 0, append(args, "-d", day)...)
			api.wantRequests(t, searchRequest)
		})
	}
}

func TestSearchFailureNeverCreates(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		err        error
	}{
		{"unauthorized", "", 401, nil},
		{"missing endpoint", "", 404, nil},
		{"rate limited", "", 429, nil},
		{"server error", "", 500, nil},
		{"network", "", 0, errors.New("connection reset")},
		{"invalid JSON", "{", 200, nil},
		{"trailing JSON", `{"total_count":0,"posts":[]}{}`, 200, nil},
		{"missing result", "{}", 200, nil},
		{"missing count", `{"posts":[]}`, 200, nil},
		{"null count", `{"total_count":null,"posts":[]}`, 200, nil},
		{"null posts", `{"total_count":0,"posts":null}`, 200, nil},
		{"inconsistent count", `{"total_count":1,"posts":[]}`, 200, nil},
		{"unexpected post", `{"total_count":0,"posts":[{"number":729,"category":"` + category + `"}]}`, 200, nil},
		{"negative count", `{"total_count":-1,"posts":[{"number":729,"category":"` + category + `"}]}`, 200, nil},
		{"missing body", `{"total_count":1,"posts":[{"number":729,"category":"` + category + `"}]}`, 200, nil},
		{"wrong category", `{"total_count":1,"posts":[{"number":729,"body_md":"","category":"another day"}]}`, 200, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupCLI(t)
			api.searchStatus, api.searchBody, api.networkErr = tc.status, tc.body, tc.err
			msg := "検索"
			if tc.status == 429 {
				msg = "API検索エラー: rate limit exceeded"
			} else if tc.status >= 400 {
				msg = fmt.Sprintf("status %d", tc.status)
			}
			checkJSONError(t, msg, 0, "add", "--text", "投稿", "-d", day)
			api.wantRequests(t, searchRequest)
		})
	}
}

func TestSearchCountReadFailure(t *testing.T) {
	// 0件のJSONが届いても、レスポンスを最後まで読み切れなかったら採用しない。
	api := setupCLI(t)
	api.searchReader = io.MultiReader(strings.NewReader(`{"total_count":0,"posts":[]}`), iotest.ErrReader(io.ErrUnexpectedEOF))
	checkJSONError(t, "unexpected EOF", 0, "add", "--text", "投稿")
	api.wantRequests(t, searchRequest)
}

func TestRateLimitJSON(t *testing.T) {
	api := setupCLI(t)
	api.remaining = "0"
	api.writeStatus = 429
	checkJSONError(t, "API作成エラー: rate limit exceeded", 0, "add", "--text", "メモ")
	api.wantRequests(t, searchRequest, createRequest)

	api.writeStatus = 0
	out, stderr := invoke(t, 0, "add", "--text", "メモ", "--json")
	if !json.Valid([]byte(out)) || !strings.Contains(stderr, "Warning: esa.io API rate limit remaining: 0") {
		t.Fatalf("out=%q, stderr=%q", out, stderr)
	}
}

func TestWriteFailure(t *testing.T) {
	for _, tc := range []struct {
		status  int
		message string
		args    []string
	}{
		{400, "API作成エラー", []string{"add", "--text", "メモ"}},
		{403, "API更新エラー", []string{"edit", "--text", "修正", "-t", entryID}},
		{429, "API更新エラー: rate limit exceeded", []string{"delete", "-t", entryID}},
		{500, "API更新エラー", []string{"rename", "--name", "改名"}},
	} {
		t.Run(tc.args[0], func(t *testing.T) {
			api := setupCLI(t)
			api.writeStatus = tc.status
			want := []string{searchRequest, createRequest}
			if tc.args[0] != "add" {
				api.post = dailyPost(entryBlock(entryID, "元のメモ"))
				want = []string{searchRequest, getRequest, updateRequest}
			}
			checkJSONError(t, tc.message, 0, append(tc.args, "-d", day)...)
			api.wantRequests(t, want...)
		})
	}
}

func TestRateLimitWarning(t *testing.T) {
	for _, tc := range []struct {
		remaining string
		warn      bool
	}{{"0", true}, {"19", true}, {"20", false}, {"unknown", false}} {
		t.Run(tc.remaining, func(t *testing.T) {
			api := setupCLI(t)
			api.remaining = tc.remaining
			_, stderr := invoke(t, 0, "add", "--text", "テスト")
			want := ""
			if tc.warn {
				want = strings.Repeat(fmt.Sprintf("Warning: esa.io API rate limit remaining: %s\n", tc.remaining), 2)
			}
			if stderr != want {
				t.Fatalf("stderr=%q, want %q", stderr, want)
			}
		})
	}
}
