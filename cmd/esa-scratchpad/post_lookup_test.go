package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func searchSnapshot(t *testing.T, post map[string]any) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"posts": []any{post}, "total_count": 1})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAddWhileSearchLags(t *testing.T) {
	for _, name := range []string{"not indexed", "old body"} {
		t.Run(name, func(t *testing.T) {
			api := setupCLI(t)
			api.searchBody = `{"total_count":0,"posts":[]}`
			want := []string{searchRequest, createRequest}
			suffix := ""
			if name == "old body" {
				api.searchBody = searchSnapshot(t, dailyPost(entryBlock("080000000000", "古い内容")))
				suffix = entryBlock("080000000000", "変更済み")
				api.post = dailyPost(suffix, "記録")
				suffix = "\n\n" + suffix
				want = []string{searchRequest, getRequest, updateRequest}
			}
			for _, note := range []string{"追記A", "追記B"} {
				invoke(t, 0, "add", "--text", note, "-t", entryID, "-d", day)
			}
			api.wantRequests(t, append(want, getRequest, updateRequest)...)
			body := entryBlock("153000123457", "追記B") + "\n\n" + entryBlock(entryID, "追記A") + suffix
			if api.post["body_md"] != body {
				t.Fatalf("body = %q, want %q", api.post["body_md"], body)
			}
			if suffix != "" && !reflect.DeepEqual(api.post["tags"], []any{"記録", "月曜日"}) {
				t.Fatal("lost current tags")
			}
		})
	}
}

// 投稿直後に別の端末から同じ時刻で追記する。検索はまだ0件で、記事番号の記録もない。
func TestAddByNumberWhileSearchLags(t *testing.T) {
	api := setupCLI(t)
	api.searchBody = `{"total_count":0,"posts":[]}`
	invoke(t, 0, "add", "-d", day, "-t", entryID, "--text", "最初")
	api.wantRequests(t, searchRequest, createRequest)

	t.Setenv("XDG_STATE_HOME", t.TempDir())
	api.requests = nil
	out, stderr := invoke(t, 0, "add", "--post-number", "729", "--expected-revision=1",
		"-t", entryID, "--text", "別端末", "--json")
	api.wantRequests(t, getRequest, updateRequest)
	const next = "153000123457"
	want := entryBlock(next, "別端末") + "\n\n" + entryBlock(entryID, "最初")
	if stderr != "" || !strings.Contains(out, testURL+"#"+next) || api.post["body_md"] != want {
		t.Fatalf("stdout=%s stderr=%q post=%v", out, stderr, api.post)
	}
	dir, err := stateDirPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "posts.json")); !os.IsNotExist(err) {
		t.Fatalf("unexpected posts.json or stat error: %v", err)
	}
}

// 検索結果ではなく、番号で取得した最新の未整形の本文・版・更新者を送る。
func TestDailyUpdateMergeBase(t *testing.T) {
	api := setupCLI(t)
	api.searchBody = searchSnapshot(t, dailyPost(entryBlock(entryID, "古いメモ")))
	raw := strings.ReplaceAll(entryBlock(entryID, "最新のメモ"), "\n", "\r\n")
	api.post = dailyPost(raw, "月曜日")
	api.post["revision_number"] = 8
	api.post["updated_by"] = map[string]any{"screen_name": "other"}
	invoke(t, 0, "add", "-d", day, "--text", "追加")
	api.wantRequests(t, searchRequest, getRequest, updateRequest)
	want := map[string]any{"body_md": raw, "number": float64(8), "user": "other"}
	if !reflect.DeepEqual(api.lastWrite["original_revision"], want) {
		t.Fatalf("patch=%v, want original_revision=%v", api.lastWrite, want)
	}
}

func TestDirectLookupRejectsStaleTarget(t *testing.T) {
	for _, name := range []string{"cached missing", "cached moved", "cached forbidden", "cached server error", "cold moved", "cold deleted", "cached ambiguous"} {
		t.Run(name, func(t *testing.T) {
			api := setupCLI(t)
			args := []string{"add", "-d", day, "--text", "追加"}
			if strings.HasPrefix(name, "cached") {
				invoke(t, 0, args...)
			}
			api.requests, api.lastWrite = nil, nil
			api.searchBody = searchSnapshot(t, dailyPost("古い本文"))
			want := []string{getRequest, searchRequest}
			switch name {
			case "cached missing":
				api.post = nil
				api.searchBody = `{"posts":[],"total_count":0}`
			case "cached moved":
				api.post["category"] = category + "/別"
			case "cached forbidden", "cached server error":
				api.getStatus = 403
				if name == "cached server error" {
					api.getStatus = 500
				}
				want = []string{getRequest}
			case "cached ambiguous":
				api.post = nil
				api.searchBody = `{"posts":[{"number":729,"body_md":"","category":"` + category + `"}],"total_count":2}`
			case "cold moved", "cold deleted":
				if name == "cold moved" {
					api.post = dailyPost("")
					api.post["category"] = "別"
				}
				want = []string{searchRequest, getRequest}
			}
			_, stderr := invoke(t, 1, args...)
			api.wantRequests(t, want...)
			if stderr == "" || api.lastWrite != nil {
				t.Fatalf("stderr=%q write=%v", stderr, api.lastWrite)
			}
		})
	}
}

func TestReplacementPost(t *testing.T) {
	api := setupCLI(t)
	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := make(postIndex).save(dir, "demo", category, postRef{Number: 728}); err != nil {
		t.Fatal(err)
	}
	api.post = dailyPost(entryBlock(entryID, "残す"))
	invoke(t, 0, "add", "-d", day, "--text", "新規")
	api.wantRequests(t, "GET "+postsPath+"/728", searchRequest, getRequest, updateRequest)
	api.requests = nil
	invoke(t, 0, "rename", "-d", day, "--name", "変更")
	api.wantRequests(t, getRequest, updateRequest)
}

func TestInterruptedCreate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		api := setupCLI(t)
		api.writeStatus = 500
		args := []string{"add", "-d", day, "--text", "メモ"}
		checkJSONError(t, "作成エラー", 0, args...)
		api.wantRequests(t, searchRequest, createRequest)
		api.requests = nil
		api.writeStatus = 0
		time.Sleep(119 * time.Second)
		checkJSONError(t, "前回の作成結果", 0, args...)
		api.wantRequests(t, searchRequest)
		api.requests = nil
		time.Sleep(time.Second)
		invoke(t, 0, args...)
		api.wantRequests(t, searchRequest, createRequest)
	})
}

// esaでは作成済みだが、応答の読み込みまたはローカルの保存が失敗する。
type afterCreate struct {
	*fakeESA
	after func(*http.Response) error
}

func (a afterCreate) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := a.fakeESA.RoundTrip(r)
	if err == nil && r.Method == "POST" {
		if err := a.after(resp); err != nil {
			resp.Body.Close()
			return nil, err
		}
	}
	return resp, err
}

func TestCreateNetworkError(t *testing.T) {
	api := setupCLI(t)
	http.DefaultTransport = afterCreate{api, func(*http.Response) error { return io.ErrUnexpectedEOF }}
	api.searchBody = `{"posts":[],"total_count":0}`
	args := []string{"add", "-d", day, "--text", "先行"}
	checkJSONError(t, "作成エラー", 0, args...)
	checkJSONError(t, "前回の作成結果", 0, args...)
	api.wantRequests(t, searchRequest, createRequest, searchRequest)
}

func TestCreateResponseLost(t *testing.T) {
	api := setupCLI(t)
	http.DefaultTransport = afterCreate{api, func(resp *http.Response) error {
		resp.Body.Close()
		resp.Body = io.NopCloser(strings.NewReader("{"))
		return nil
	}}
	checkJSONError(t, "作成エラー", 0, "add", "-d", day, "--text", "先行")
	api.wantRequests(t, searchRequest, createRequest)
	api.requests = nil
	api.searchBody = `{"posts":[],"total_count":0}`
	args := []string{"add", "-d", day, "--text", "後続"}
	checkJSONError(t, "前回の作成結果", 0, args...)
	api.wantRequests(t, searchRequest)
	api.requests, api.searchBody = nil, ""
	invoke(t, 0, args...)
	api.wantRequests(t, searchRequest, getRequest, updateRequest)
	if body := api.post["body_md"].(string); !strings.Contains(body, "先行") || !strings.Contains(body, "後続") {
		t.Fatal(body)
	}
}

func TestIndexSaveFailedAfterPost(t *testing.T) {
	for _, status := range []int{201, 429} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			api := setupCLI(t)
			api.writeStatus = status
			path := filepath.Join(os.Getenv("XDG_STATE_HOME"), "esa-scratchpad", "posts.json")
			http.DefaultTransport = afterCreate{api, func(resp *http.Response) error {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
				return nil
			}}
			if status == 429 {
				_, stderr := invoke(t, 1, "add", "-d", day, "--text", "上限", "--json")
				if !json.Valid([]byte(stderr)) || !strings.Contains(stderr, "rate limit") || !strings.Contains(stderr, "posts.json") {
					t.Fatalf("stderr=%s", stderr)
				}
			} else {
				out, warning := invoke(t, 0, "add", "-d", day, "--text", "投稿済み", "--json")
				if !json.Valid([]byte(out)) || !strings.Contains(warning, "#729") || !strings.Contains(warning, "再投稿しない") {
					t.Fatalf("out=%s warning=%s", out, warning)
				}
			}
			api.wantRequests(t, searchRequest, createRequest)
		})
	}
}

func TestRejectedCreateCanBeCorrectedImmediately(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 422, 429} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			api := setupCLI(t)
			api.writeStatus = status
			args := []string{"add", "-d", day, "--text", "メモ"}
			checkJSONError(t, "API作成エラー", 0, args...)
			api.writeStatus = 0
			invoke(t, 0, args...)
			api.wantRequests(t, searchRequest, createRequest, searchRequest, createRequest)
		})
	}
}
