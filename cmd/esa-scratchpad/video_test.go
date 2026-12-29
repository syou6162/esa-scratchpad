package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/syou6162/esa-go/esa"
)

// 動画は拡張子でMIMEを決め、ファイルのバイト列を変換せずに送る。
// ここでは実際の動画デコードを行わないため、小さい固定データを使う。
func testVideoFile(t *testing.T, api *imageTransport, name string) string {
	t.Helper()
	data := []byte("video test data: " + name)
	api.files[name] = data
	path := filepath.Join(api.dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func videoBlock(number int, name string) string {
	url := "https://images.esa.io/uploads/" + name
	return fmt.Sprintf(`<video controls src="%s" width="100%%"></video>

[動画%d](%s)`, url, number, url)
}

func TestVideoUploadFormats(t *testing.T) {
	api := setupImageCLI(t)
	args := []string{"add", "-d", day, "-t", entryID, "--json"}
	requests := []string{searchRequest}
	var blocks []string
	for i, name := range []string{"a.MOV", "b.mp4", "c.m4v", "d.webm", "e.ogv"} {
		args = append(args, "--video", testVideoFile(t, api, name))
		requests = append(requests, "policy "+name, "upload "+name)
		blocks = append(blocks, videoBlock(i+1, name))
	}
	out, stderr := invoke(t, 0, args...)
	api.wantRequests(t, append(requests, searchRequest, createRequest)...)
	text := strings.Join(blocks, "\n\n")
	if !strings.Contains(out, testURL+"#"+entryID) || stderr != "" || api.post["body_md"] != entryBlock(entryID, text) {
		t.Fatalf("stdout=%q stderr=%q post=%v, want text=%q", out, stderr, api.post, text)
	}
	got, _ := invoke(t, 0, "get", "-p729", "-t", entryID, "--json")
	var result struct{ Text string }
	if err := json.Unmarshal([]byte(got), &result); err != nil || result.Text != text {
		t.Fatalf("get=%s, want text=%q", got, text)
	}
}

func TestMixedVideoImageEditByNumber(t *testing.T) {
	for _, replace := range []bool{false, true} {
		t.Run(fmt.Sprint("replace=", replace), func(t *testing.T) {
			api := setupImageCLI(t)
			const old = "元の本文\n![画像](https://example.com/old.png)"
			other := "\n\n" + entryBlock("130000000000", "別のメモ")
			before := entryBlock(entryID, old) + other
			api.post = dailyPost(before, "手動")
			api.post["revision_number"] = 9
			args := []string{"edit", "-p729", "-t", entryID,
				"--video", testVideoFile(t, api, "a.mp4"),
				"--image", filepath.Join(api.dir, "a.png"),
				"--video", testVideoFile(t, api, "b.webm")}
			text := old
			if replace {
				text = "置換後"
				args = append(args, "--text", text)
			}
			checkJSONError(t, "最新版", 0, append(args, "--expected-revision=8")...)
			api.wantRequests(t, getRequest)
			api.requests = nil
			invoke(t, 0, append(args, "--expected-revision=9")...)
			api.wantRequests(t, getRequest, "policy a.mp4", "upload a.mp4", "policy a.png", "upload a.png",
				"policy b.webm", "upload b.webm", getRequest, updateRequest)
			body := entryBlock(entryID, text+"\n\n"+videoBlock(1, "a.mp4")+"\n\n"+
				"![画像1](https://images.esa.io/uploads/a.png)\n\n"+videoBlock(2, "b.webm")) + other
			want := map[string]any{
				"body_md": body, "message": "エントリ修正",
				"original_revision": map[string]any{"body_md": before, "number": float64(9), "user": "editor"},
			}
			if !reflect.DeepEqual(api.lastWrite, want) || api.post["body_md"] != body ||
				!reflect.DeepEqual(api.post["tags"], []string{"手動"}) {
				t.Fatalf("patch=%v, post=%v, want %v", api.lastWrite, api.post, want)
			}
		})
	}
}

func TestVideoURLEscaping(t *testing.T) {
	api := setupImageCLI(t)
	api.attachmentURL = "https://images.esa.io/uploads/a(1).mp4?a=1&b=2"
	invoke(t, 0, "add", "-d", day, "-t", entryID, "--video", testVideoFile(t, api, "a.mp4"))
	want := entryBlock(entryID, `<video controls src="https://images.esa.io/uploads/a(1).mp4?a=1&amp;b=2" width="100%"></video>

[動画1](https://images.esa.io/uploads/a%281%29.mp4?a=1&b=2)`)
	if api.post["body_md"] != want {
		t.Fatalf("body=%q, want %q", api.post["body_md"], want)
	}
}

func TestVideoUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"missing path":    {"add", "--video"},
		"consumes help":   {"add", "--video", "--help"},
		"edit without ID": {"edit", "--video", "a.mp4"},
		"upsert":          {"upsert", "--match-line", "記録", "--text", "記録", "--video", "a.mp4"},
		"delete":          {"delete", "-t", entryID, "--video", "a.mp4"},
	} {
		t.Run(name, func(t *testing.T) {
			setupNoRequests(t)
			if _, stderr := invoke(t, 2, args...); stderr == "" {
				t.Fatal("missing usage error")
			}
		})
	}
}

func TestVideoInputErrors(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	valid := write("a,1.mp4", []byte("video"))
	large := write("large.mp4", []byte("video"))
	if err := os.Truncate(large, esa.MaxUploadFileSize+1); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "folder.webm")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.mp4")
	for _, tc := range []struct {
		name, want string
		args       []string
	}{
		{"empty path", "動画", []string{"add", "--video="}},
		{"missing", "missing.mp4", []string{"add", "--video", missing}},
		{"directory", "通常ファイル", []string{"edit", "-t", entryID, "--video", folder}},
		{"empty file", "空", []string{"add", "--video", write("empty.mp4", nil)}},
		{"large", "50 MiB", []string{"add", "--video", large}},
		{"unsupported extension", "動画ファイル", []string{"add", "--video", write("clip.avi", []byte("video"))}},
		{"newline", "動画ファイル", []string{"add", "--video", filepath.Join(dir, "a\nb.mp4")}},
		{"second missing", "動画2", []string{"add", "--video", valid, "--video", missing}},
		{"blank text", "空", []string{"add", "--video", valid, "--text="}},
		{"both inputs", "同時", []string{"add", "--video", valid, "--text", "記録", "--text-file", missing}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupNoRequests(t)
			checkJSONError(t, tc.want, 0, tc.args...)
		})
	}
}

func TestVideoFailureDoesNotWrite(t *testing.T) {
	for _, name := range []string{"missing target", "invalid revision", "second upload", "insecure URL", "concurrent update", "concurrent creation"} {
		t.Run(name, func(t *testing.T) {
			api := setupImageCLI(t)
			before := entryBlock(entryID, "元の本文")
			api.post = dailyPost(before, "手動")
			args := []string{"edit", "-p729", "-t", entryID, "--video", testVideoFile(t, api, "a.mp4")}
			requests := []string{getRequest}
			var want string
			switch name {
			case "missing target":
				api.post = dailyPost(entryBlock("130000000000", "別のメモ"))
				want = "見つかりません"
			case "invalid revision":
				args = append(args, "--expected-revision=2")
				want = "最新版"
			case "second upload":
				args = append(args, "--video", testVideoFile(t, api, "b.mp4"))
				api.failUpload = "b.mp4"
				requests = append(requests, "policy a.mp4", "upload a.mp4", "policy b.mp4", "upload b.mp4")
				want = "動画2のアップロード"
			case "insecure URL":
				api.insecureURL = true
				requests = append(requests, "policy a.mp4", "upload a.mp4")
				want = "動画1のURL"
			case "concurrent update":
				api.afterUpload = func() { api.post["revision_number"] = 2 }
				requests = append(requests, "policy a.mp4", "upload a.mp4", getRequest)
				want = "動画のアップロード中に記事が変更"
			case "concurrent creation":
				api.post = nil
				args = []string{"add", "-d", day, "-t", entryID, "--video", filepath.Join(api.dir, "a.mp4")}
				api.afterUpload = func() { api.post = dailyPost(before) }
				requests = []string{searchRequest, "policy a.mp4", "upload a.mp4", searchRequest}
				want = "動画のアップロード中に記事が作成"
			}
			checkJSONError(t, want, 0, args...)
			api.wantRequests(t, requests...)
			if api.lastWrite != nil {
				t.Fatalf("unexpected article write: %v", api.lastWrite)
			}
		})
	}
}
