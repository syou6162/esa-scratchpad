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
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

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
	case "add-tag":
		api.post = dailyPost(entryBlock(entryID, "記録"), "月曜日")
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

func runConcurrentWrite(t *testing.T, api *fakeESA, args ...string) {
	t.Helper()
	child, resume := startPausedWrite(t, api, args[0])
	requests := &observedRequests{fakeESA: api}
	http.DefaultTransport = requests
	// 実時間のsleepに頼らず、後続がロック待ちに入るまで進める。
	synctest.Test(t, func(t *testing.T) {
		var stderr bytes.Buffer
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
			t.Errorf("first %s: %v", args[0], err)
		}
		if code := <-done; code != 0 {
			t.Fatalf("second %s: exit %d, stderr=%s", args[0], code, &stderr)
		}
	})
	api.wantRequests(t, getRequest, updateRequest)
}

func TestConcurrentAddProcesses(t *testing.T) {
	api := setupCLI(t)
	runConcurrentWrite(t, api, "add", "-d", day, "-t", entryID, "--text", "後続")
	want := entryBlock("153000123457", "後続") + "\n\n" + entryBlock(entryID, "先行")
	if api.post["body_md"] != want {
		t.Fatalf("body=%q, want %q", api.post["body_md"], want)
	}
}

func TestConcurrentAddTagProcesses(t *testing.T) {
	api := setupCLI(t)
	t.Setenv("ESA_SCRATCHPAD_ALLOWED_TAGS", `[{"name":"卓球"},{"name":"記録"}]`)
	runConcurrentWrite(t, api, "add-tag", "-p", "729", "--tag", "記録")
	if !reflect.DeepEqual(api.post["tags"], []any{"月曜日", "卓球", "記録"}) || api.post["revision_number"] != 3 {
		t.Fatalf("post after both updates = %v", api.post)
	}
}
