package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"testing/synctest"
	"time"
)

// 作成がesaで確定し、CLIにはまだ応答が届いていないタイミングで止める。
// 親プロセスには記事番号で取得できる内容を渡すが、検索には反映させない。
type pausedCreate struct{ *fakeESA }

func (api pausedCreate) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := api.fakeESA.RoundTrip(r)
	if err == nil && r.Method == http.MethodPost {
		if err := json.NewEncoder(os.Stdout).Encode(api.post); err != nil {
			return nil, err
		}
		_, err = io.Copy(io.Discard, os.Stdin)
	}
	return resp, err
}

func TestPausedCreateHelper(t *testing.T) {
	if os.Getenv("ESA_TEST_PAUSE_CREATE") == "1" {
		api := &fakeESA{}
		http.DefaultTransport = pausedCreate{api}
		invoke(t, 0, "add", "-d", day, "-t", entryID, "--text", "先行")
		api.wantRequests(t, searchRequest, createRequest)
	}
}

func startPausedCreate(t *testing.T, api *fakeESA) (*exec.Cmd, io.WriteCloser) {
	t.Helper()
	api.searchBody = `{"posts":[],"total_count":0}`
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPausedCreateHelper$")
	child.Env = append(os.Environ(), "ESA_TEST_PAUSE_CREATE=1")
	child.Stderr = os.Stderr
	resume, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	created, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(created).Decode(&api.post); err != nil {
		cancel()
		child.Wait()
		t.Fatal(err)
	}

	return child, resume
}

func TestCreateProcessKilled(t *testing.T) {
	api := setupCLI(t)
	child, resume := startPausedCreate(t, api)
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

func TestConcurrentAddProcesses(t *testing.T) {
	api := setupCLI(t)
	child, resume := startPausedCreate(t, api)
	// 実時間のsleepに頼らず、後続がロック待ちに入るまで進める。
	synctest.Test(t, func(t *testing.T) {
		var stderr bytes.Buffer
		done := make(chan int, 1)
		go func() {
			done <- run([]string{"add", "-d", day, "-t", entryID, "--text", "後続"}, io.Discard, &stderr)
		}()
		synctest.Wait()
		if len(done) != 0 {
			t.Error("second add completed while the first was still creating the post")
		}
		if err := resume.Close(); err != nil {
			t.Error(err)
		}
		if err := child.Wait(); err != nil {
			t.Errorf("first add: %v", err)
		}
		if code := <-done; code != 0 {
			t.Fatalf("second add: exit %d, stderr=%s", code, &stderr)
		}
	})
	api.wantRequests(t, getRequest, updateRequest)
	want := entryBlock("153000123457", "後続") + "\n\n" + entryBlock(entryID, "先行")
	if api.post["body_md"] != want {
		t.Fatalf("body=%q, want %q", api.post["body_md"], want)
	}
}
