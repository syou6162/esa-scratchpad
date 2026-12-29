package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const concurrentMatchLine = "記録ID: daily"

// 書き込みがesaで確定し、CLIにはまだ応答が届いていないタイミングで止める。
// 親プロセスには記事番号で取得できる内容を渡すが、検索には反映させない。
type pausedWrite struct{ *fakeESA }

func (api pausedWrite) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := api.fakeESA.RoundTrip(r)
	if err == nil && (r.Method == http.MethodPost || r.Method == http.MethodPatch) {
		if err := json.NewEncoder(os.Stdout).Encode(api.post); err != nil {
			return nil, err
		}
		_, err = io.Copy(io.Discard, os.Stdin)
	}
	return resp, err
}

func TestPausedWriteHelper(t *testing.T) {
	api := &fakeESA{}
	switch os.Getenv("ESA_TEST_PAUSE_WRITE") {
	case "add":
		http.DefaultTransport = pausedWrite{api}
		invoke(t, 0, "add", "-d", day, "-t", entryID, "--text", "先行")
		api.wantRequests(t, searchRequest, createRequest)
	case "upsert":
		http.DefaultTransport = pausedWrite{api}
		invoke(t, 0, "upsert", "-d", day, "-t", entryID, "--match-line", concurrentMatchLine, "--text", "先行\n"+concurrentMatchLine)
		api.wantRequests(t, searchRequest, createRequest)
	case "add-tag":
		api.post = dailyPost(entryBlock(entryID, "記録"), "月曜日")
		api.post["revision_number"] = 9
		http.DefaultTransport = pausedWrite{api}
		invoke(t, 0, "add-tag", "-p", "729", "--tag", "卓球")
		api.wantRequests(t, getRequest, updateRequest)
	}
}

func startPausedWrite(t *testing.T, api *fakeESA, action string) (*exec.Cmd, io.WriteCloser) {
	t.Helper()
	api.searchBody = `{"posts":[],"total_count":0}`
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPausedWriteHelper$")
	child.Env = append(os.Environ(), "ESA_TEST_PAUSE_WRITE="+action)
	child.Stderr = os.Stderr
	resume, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	written, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(written).Decode(&api.post); err != nil {
		cancel()
		child.Wait()
		t.Fatal(err)
	}
	// fakeESA は次の PATCH でリビジョン番号を int として読み取る。
	if rev, ok := api.post["revision_number"].(float64); ok {
		api.post["revision_number"] = int(rev)
	}
	return child, resume
}

func TestCreateProcessKilled(t *testing.T) {
	api := setupCLI(t)
	child, resume := startPausedWrite(t, api, "add")
	defer resume.Close()
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Fatal("child unexpectedly succeeded")
	}
	// ロック解放後も作成結果がわかるまで二重POSTを避ける。
	args := []string{"add", "-d", day, "-t", entryID, "--text", "後続"}
	checkJSONError(t, "前回の作成結果", 0, args...)
	api.wantRequests(t, searchRequest)
	api.requests, api.searchBody = nil, ""
	invoke(t, 0, args...)
	api.wantRequests(t, searchRequest, getRequest, updateRequest)
}

type observedRequests struct {
	*fakeESA
	started atomic.Bool
}

func (api *observedRequests) RoundTrip(r *http.Request) (*http.Response, error) {
	api.started.Store(true)
	return api.fakeESA.RoundTrip(r)
}

func runConcurrentWrite(t *testing.T, api *fakeESA, first string, wantCode int, args ...string) string {
	t.Helper()
	child, resume := startPausedWrite(t, api, first)
	requests := &observedRequests{fakeESA: api}
	http.DefaultTransport = requests
	var stderr bytes.Buffer
	// 実時間のsleepに頼らず、後続がロック待ちに入るまで進める。
	synctest.Test(t, func(t *testing.T) {
		done := make(chan int, 1)
		go func() {
			done <- run(args, io.Discard, &stderr)
		}()
		synctest.Wait()
		if len(done) != 0 || requests.started.Load() {
			t.Errorf("second %s did not wait for the lock before GET", args[0])
		}
		if err := resume.Close(); err != nil {
			t.Error(err)
		}
		if err := child.Wait(); err != nil {
			t.Errorf("first %s: %v", first, err)
		}
		if code := <-done; code != wantCode {
			t.Fatalf("second %s: exit %d, stderr=%s", args[0], code, &stderr)
		}
	})
	return stderr.String()
}

func TestConcurrentAddProcesses(t *testing.T) {
	api := setupCLI(t)
	runConcurrentWrite(t, api, "add", 0, "add", "-d", day, "-t", entryID, "--text", "後続")
	api.wantRequests(t, getRequest, updateRequest)
	want := entryBlock("153000123457", "後続") + "\n\n" + entryBlock(entryID, "先行")
	if api.post["body_md"] != want {
		t.Fatalf("body=%q, want %q", api.post["body_md"], want)
	}
}

func TestConcurrentAddTagProcesses(t *testing.T) {
	api := setupCLI(t)
	t.Setenv("ESA_SCRATCHPAD_ALLOWED_TAGS", `[{"name":"卓球"},{"name":"記録"}]`)
	runConcurrentWrite(t, api, "add-tag", 0, "add-tag", "-p", "729", "--tag", "記録")
	api.wantRequests(t, getRequest, updateRequest)
	if !reflect.DeepEqual(api.post["tags"], []any{"月曜日", "卓球", "記録"}) || api.post["revision_number"] != 11 {
		t.Fatalf("post after both updates = %v", api.post)
	}
}

func TestConcurrentUpsertProcesses(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		requests   []string
		revision   int
	}{
		{"update", "後続", []string{getRequest, updateRequest}, 2},
		{"replay", "先行", []string{getRequest}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupCLI(t)
			text := tc.text + "\n" + concurrentMatchLine
			// 検索反映前でも先行のメモを見つけ、後続の新規作成用IDは使わない。
			runConcurrentWrite(t, api, "upsert", 0, "upsert", "-d", day, "-t", "180000000000",
				"--match-line", concurrentMatchLine, "--text", text)
			api.wantRequests(t, tc.requests...)
			if api.post["body_md"] != entryBlock(entryID, text) || api.post["revision_number"] != tc.revision ||
				api.post["category"] != category || api.post["name"] != "ラクガキ帳" ||
				!reflect.DeepEqual(api.post["tags"], []any{"月曜日"}) {
				t.Fatalf("post after both upserts = %v", api.post)
			}
		})
	}
}

func TestConcurrentRollbackAfterTag(t *testing.T) {
	checkStaleWriteAfterTag(t, "rollback", "-r7")
}

func TestConcurrentPostUpdatesAfterTag(t *testing.T) {
	for _, args := range [][]string{
		{"add", "--text", "追記"},
		// 本文が同一でも、ロックを待っている間に版が進んだら unchanged を返さない。
		{"upsert", "--match-line", "記録", "--text", "記録"},
		{"edit", "-t", entryID, "--text", "修正"},
		{"delete", "-t", entryID},
		{"rename", "--name", "新しいタイトル"},
		{"add-tag", "--tag", "読書"},
		{"remove-tag", "--tag", "卓球"},
	} {
		t.Run(args[0], func(t *testing.T) {
			checkStaleWriteAfterTag(t, args...)
		})
	}
}

func checkStaleWriteAfterTag(t *testing.T, args ...string) {
	t.Helper()
	api := setupCLI(t)
	t.Setenv(allowedTagsEnv, exampleTags)
	// 先行プロセスが版9から版10へ更新。版9を確認していた後続は書き込まない。
	stderr := runConcurrentWrite(t, api, "add-tag", 1, append(args, "-p729", "--expected-revision=9")...)
	api.wantRequests(t, getRequest)
	if !strings.Contains(stderr, "最新版") || api.post["revision_number"] != 10 ||
		api.post["name"] != "既存のメモ" || api.post["body_md"] != entryBlock(entryID, "記録") ||
		!reflect.DeepEqual(api.post["tags"], []any{"月曜日", "卓球"}) {
		t.Fatalf("post=%v, stderr=%q", api.post, stderr)
	}
}
