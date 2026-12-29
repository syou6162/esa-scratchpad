package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

func TestReadDayUsesFreshPostWithoutCreatingState(t *testing.T) {
	api := setupCLI(t)
	api.searchBody = searchSnapshot(t, dailyPost(entryBlock(entryID, "検索に残る旧版")))
	api.post = dailyPost(entryBlock(entryID, "更新済み"))
	out, _ := invoke(t, 0, "get", "-t", entryID, "-d", day, "--json")
	api.wantRequests(t, searchRequest, getRequest)
	var got struct{ Text string }
	if api.query != `on:"`+category+`"` || json.Unmarshal([]byte(out), &got) != nil || got.Text != "更新済み" {
		t.Fatalf("query=%q, result=%s", api.query, out)
	}
	if files, err := os.ReadDir(os.Getenv("XDG_STATE_HOME")); err != nil || len(files) != 0 {
		t.Fatalf("read created local state: %v, %v", files, err)
	}
}

func TestReadDayWhileWriterHoldsLock(t *testing.T) {
	api := setupCLI(t)
	api.searchBody = `{"posts":[],"total_count":0}`
	api.post = dailyPost(entryBlock(entryID, "検索反映前"))
	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	lock, err := acquireWriteLock(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	path := filepath.Join(dir, "posts.json")
	const before = `{"demo": {"` + category + `": {"number": 729}}}`
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		for _, action := range []string{"list", "get-post"} {
			out, _ := invoke(t, 0, action, "--date", day, "--json")
			if !strings.Contains(out, "検索反映前") {
				t.Fatal(out)
			}
		}
	})
	api.wantRequests(t, getRequest, getRequest)
	if after, err := os.ReadFile(path); err != nil || string(after) != before {
		t.Fatalf("read changed index: %q, %v", after, err)
	}
}

func TestReadByNumberBypassesLocalState(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost(entryBlock(entryID, "別の日"))
	api.post["category"] = "別の帳面/2024/02/29"
	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "posts.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := invoke(t, 0, "get", "--post-number", "729", "-c", "別の帳面", "-t", entryID, "--json")
	invoke(t, 0, "get-post", "-p729", "-c", "別の帳面")
	invoke(t, 0, "rename", "-p729", "-c", "別の帳面", "--name", "新しい題")
	api.wantRequests(t, getRequest, getRequest, getRequest, updateRequest)
	if after, err := os.ReadFile(path); err != nil || string(after) != "{" || !strings.Contains(out, "別の日") {
		t.Fatalf("index=%q, err=%v, result=%s", after, err, out)
	}
}

func TestReadRejectsUnverifiedTarget(t *testing.T) {
	const secret = "表示してはいけない内容"
	ensureError := func(t *testing.T, args ...string) {
		t.Helper()
		_, stderr := invoke(t, 1, append(args, "--json")...)
		var got struct {
			Success *bool
			Error   string
		}
		if json.Unmarshal([]byte(stderr), &got) != nil || got.Success == nil || *got.Success || got.Error == "" || strings.Contains(stderr, secret) {
			t.Fatalf("unexpected error output: %s", stderr)
		}
	}
	for _, path := range []string{
		"2026/05/18", "別の帳面/2026/05/18", "日報/ラクガキ帳-old/2026/05/18", "日報/ラクガキ帳/2026/02/29",
		"日報/ラクガキ帳/2026/5/18", "日報/ラクガキ帳/別/2026/05/18", category + "/別",
	} {
		t.Run(path, func(t *testing.T) {
			api := setupCLI(t)
			api.post = dailyPost(entryBlock(entryID, secret))
			api.post["category"] = path
			ensureError(t, "list", "--post-number", "729")
			ensureError(t, "get", "--post-number", "729", "-t", entryID)
			ensureError(t, "get-post", "-p729")
			ensureError(t, "rename", "-p729", "--expected-revision=1", "--name", "新しい題")
			api.wantRequests(t, getRequest, getRequest, getRequest, getRequest)
		})
	}
	t.Run("ambiguous day", func(t *testing.T) {
		api := setupCLI(t)
		api.searchBody = `{"posts":[{"number":729,"body_md":"","category":"` + category + `"}],"total_count":2}`
		ensureError(t, "list", "-d", day)
		api.wantRequests(t, searchRequest)
	})
	t.Run("moved since search", func(t *testing.T) {
		api := setupCLI(t)
		api.post = dailyPost(entryBlock(entryID, secret))
		api.searchBody = searchSnapshot(t, api.post)
		api.post["category"] = "日報/ラクガキ帳/2026/05/19"
		ensureError(t, "get", "-d", day, "-t", entryID)
		api.wantRequests(t, searchRequest, getRequest)
	})
	block := entryBlock(entryID, secret)
	for name, body := range map[string]string{
		"not found": "", "malformed": block + "\n\n" + secret, "duplicate": block + "\n\n" + block,
		"missing ID": entryBlock("000000000000", secret),
	} {
		t.Run(name, func(t *testing.T) {
			api := setupCLI(t)
			if body != "" {
				api.post = dailyPost(body)
			}
			ensureError(t, "get", "--post-number", "729", "-t", entryID)
			api.wantRequests(t, getRequest)
		})
	}
}
