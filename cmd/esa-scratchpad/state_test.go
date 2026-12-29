package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestLockTimeoutBeforeRequests(t *testing.T) {
	setupNoRequests(t)
	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	lock, err := acquireWriteLock(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	synctest.Test(t, func(t *testing.T) {
		for _, args := range [][]string{
			{"add", "--text", "追加"},
			{"upsert", "--match-line", "識別行", "--text", "識別行"},
			{"edit", "-t", entryID, "--text", "変更"},
			{"delete", "-t", entryID},
			{"edit", "-p729", "--expected-revision=9", "-t", entryID, "--text", "修正"},
			{"delete", "-p729", "--expected-revision=9", "-t", entryID},
			{"rename", "--name", "表題"},
			{"rename", "-p729", "--expected-revision=9", "--name", "表題"},
			{"rollback", "-p729", "-r7", "--expected-revision=9"},
		} {
			start := time.Now()
			_, stderr := invoke(t, 1, append(args, "--json")...)
			var got map[string]any
			want := map[string]any{
				"success": false, "action": args[0], "error": "lock_timeout",
				"retryable": true, "message": "別の処理が実行中です。数秒後に再試行してください。",
			}
			if json.Unmarshal([]byte(stderr), &got) != nil || !reflect.DeepEqual(got, want) || time.Since(start) != 10*time.Second {
				t.Fatalf("%s after %v: %s", args, time.Since(start), stderr)
			}
		}
		_, stderr := invoke(t, 1, "add", "--text", "追加")
		if !strings.Contains(stderr, "再試行") {
			t.Fatal(stderr)
		}
	})
}

func TestPostIndexIsolation(t *testing.T) {
	dir := t.TempDir()
	index := make(postIndex)
	// 同じチームの別カテゴリ・別日、同じカテゴリの別チームを混同しない。
	for i, key := range [][2]string{
		{"demo", category}, {"demo", "別/2026/05/18"},
		{"demo", "日報/ラクガキ帳/2026/05/19"}, {"other", category},
	} {
		if err := index.save(dir, key[0], key[1], postRef{Number: i + 1}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := readPostIndex(dir)
	if err != nil || !reflect.DeepEqual(got, index) || len(got["demo"]) != 3 || got["demo"][category].Number != 1 || got["other"][category].Number != 4 {
		t.Fatalf("loaded %#v: %v", got, err)
	}
	children, err := os.ReadDir(dir)
	if err != nil || len(children) != 1 || children[0].Name() != "posts.json" {
		t.Fatalf("state files %v: %v", children, err)
	}
	info, err := children[0].Info()
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state file permissions %v: %v", info, err)
	}
}

func TestStateDirDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "relative")
	dir, err := stateDir()
	if err != nil || dir != filepath.Join(home, ".local", "state", "esa-scratchpad") {
		t.Fatalf("state dir %q: %v", dir, err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("state dir permissions %v: %v", info, err)
	}
}

func TestInvalidStateStopsBeforeRequest(t *testing.T) {
	setupNoRequests(t)
	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "posts.json")
	for _, data := range []string{
		"{", "null", `{"demo": null}`, `{"demo":{"c":{}}}`, `{"demo":{"c":{"number":-1}}}`,
		`{"demo":{"c":{"pending_until":-1}}}`, `{"demo":{"c":{"number":1,"pending_until":12}}}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		checkJSONError(t, "posts.json", 0, "add", "--text", "投稿")
		if b, err := os.ReadFile(path); err != nil || string(b) != data {
			t.Fatalf("damaged index replaced: %q, %v", b, err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	checkJSONError(t, "posts.json", 0, "add", "--text", "投稿")
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "scratchpad.lock"))
	checkJSONError(t, "scratchpad.lock", 0, "add", "--text", "投稿")
}

func TestAtomicSaveFailure(t *testing.T) {
	dir := t.TempDir()
	index := make(postIndex)
	if err := index.save(filepath.Join(dir, "absent"), "demo", category, postRef{Number: 1}); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "posts.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := index.save(dir, "demo", category, postRef{Number: 1}); err == nil {
		t.Fatal("expected rename failure")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("left temp file or replaced directory: %v, %v", entries, err)
	}
}

// 日付での読み取りが posts.json を開いている間も、書き手は番号を保存できる。
func TestPostIndexReplacementWhileReading(t *testing.T) {
	dir := t.TempDir()
	index := make(postIndex)
	if err := index.save(dir, "demo", category, postRef{Number: 728}); err != nil {
		t.Fatal(err)
	}
	reader, err := os.OpenInRoot(dir, "posts.json")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := index.save(dir, "demo", category, postRef{Number: 729}); err != nil {
		t.Fatal(err)
	}
	var old postIndex
	if err := json.NewDecoder(reader).Decode(&old); err != nil || old["demo"][category].Number != 728 {
		t.Fatalf("open reader got %#v, %v", old, err)
	}
	current, err := readPostIndex(dir)
	if err != nil || !reflect.DeepEqual(current, index) {
		t.Fatalf("new reader got %#v, %v", current, err)
	}
}
