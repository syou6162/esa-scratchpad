package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestTagOperationsWhileWriterHoldsLock(t *testing.T) {
	api := setupCLI(t)
	t.Setenv("ESA_SCRATCHPAD_ALLOWED_TAGS", `[{"name":"卓球"}]`)
	api.post = dailyPost("", "卓球")
	api.searchBody = `{"posts":[],"total_count":0}`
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
		checkJSONError(t, "lock_timeout", 0, "add-tag", "-d", day, "--tag", "卓球")
		checkJSONError(t, "lock_timeout", 0, "remove-tag", "-p", "729", "--tag", "卓球")
		api.wantRequests(t)

		start := time.Now()
		out, _ := invoke(t, 0, "list-tags", "-d", day, "--json")
		if !strings.Contains(out, "卓球") || time.Since(start) != 0 {
			t.Fatalf("list-tags returned %q after %v", out, time.Since(start))
		}
	})
	api.wantRequests(t, getRequest)
	if after, err := os.ReadFile(path); err != nil || string(after) != before {
		t.Fatalf("changed index: %q, %v", after, err)
	}
}

func TestTagOperationsRejectForeignPost(t *testing.T) {
	api := setupCLI(t)
	t.Setenv("ESA_SCRATCHPAD_ALLOWED_TAGS", `[{"name":"卓球"}]`)
	api.post = dailyPost("", "卓球")
	api.post["category"] = "日報/ラクガキ帳-old/2026/05/18"
	checkJSONError(t, "カテゴリ", 0, "list-tags", "-p", "729")
	checkJSONError(t, "カテゴリ", 0, "add-tag", "-p", "729", "--tag", "卓球")
	checkJSONError(t, "カテゴリ", 0, "remove-tag", "-p", "729", "--tag", "卓球")
	api.wantRequests(t, getRequest, getRequest, getRequest)
}

func TestTagUpdateWhileSearchLags(t *testing.T) {
	api := setupCLI(t)
	t.Setenv("ESA_SCRATCHPAD_ALLOWED_TAGS", `[{"name":"卓球"}]`)
	checkJSONError(t, "指定日付の投稿", 0, "add-tag", "-d", day, "--tag", "卓球")
	api.wantRequests(t, searchRequest)

	api.requests = nil
	api.searchBody = `{"posts":[],"total_count":0}`
	invoke(t, 0, "add", "-d", day, "--text", "記録")
	invoke(t, 0, "add-tag", "-d", day, "--tag", "卓球")
	api.wantRequests(t, searchRequest, createRequest, getRequest, updateRequest)
}

func TestTagUpdateUsesLatestTags(t *testing.T) {
	api := setupCLI(t)
	t.Setenv("ESA_SCRATCHPAD_ALLOWED_TAGS", `[{"name":"卓球"}]`)
	api.searchBody = searchSnapshot(t, dailyPost("", "卓球", "古いタグ"))
	api.post = dailyPost("", "最新タグ", "月曜日")
	invoke(t, 0, "add-tag", "-d", day, "--tag", "卓球")
	api.wantRequests(t, searchRequest, getRequest, updateRequest)
	if !reflect.DeepEqual(api.lastWrite["tags"], []any{"最新タグ", "月曜日", "卓球"}) {
		t.Fatalf("tags = %v", api.lastWrite["tags"])
	}
}
