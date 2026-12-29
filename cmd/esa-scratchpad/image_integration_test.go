package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	imagePolicyRequest = "POST /v1/teams/demo/attachments/policies"
	imageUploadURL     = "https://storage.example.com/files?q=signed"
)

// 記事の検索・作成・更新はfakeESAに任せ、ポリシー取得と画像送信も同じ履歴に記録する。
type imageTransport struct {
	*fakeESA
	t                *testing.T
	dir              string
	files            map[string][]byte
	failPolicy       bool
	failUpload       string
	invalidURL       bool
	attachmentURL    string
	insecureEndpoint bool
	insecureURL      bool
	redirect         bool
	afterUpload      func()
}

func setupImageCLI(t *testing.T) *imageTransport {
	t.Helper()
	api := &imageTransport{fakeESA: setupCLI(t), t: t, dir: t.TempDir(), files: map[string][]byte{}}
	http.DefaultTransport = api
	for i, name := range []string{"a.png", "b.png"} {
		img := image.NewGray(image.Rect(0, 0, 1, 1))
		img.SetGray(0, 0, color.Gray{Y: uint8(i)})
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			t.Fatal(err)
		}
		api.files[name] = data.Bytes()
		if err := os.WriteFile(filepath.Join(api.dir, name), data.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return api
}

func (api *imageTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	request := r.Method + " " + r.URL.Path
	upload := r.Method == http.MethodPost && r.URL.String() == imageUploadURL
	if request != imagePolicyRequest && !upload {
		return api.fakeESA.RoundTrip(r)
	}
	if r.Body != nil {
		defer r.Body.Close()
	}
	t := api.t
	if !upload && (r.URL.Scheme != "https" || r.URL.Host != "api.esa.io" || r.Header.Get("Authorization") != "Bearer "+testToken) {
		t.Fatalf("invalid esa request: %s", request)
	}
	status := http.StatusOK
	headers := http.Header{}
	var payload any
	switch {
	case request == imagePolicyRequest:
		var in struct {
			Name, Type string
			Size       int
		}
		err := json.NewDecoder(r.Body).Decode(&in)
		types := map[string]string{
			".png": "image/png", ".mov": "video/quicktime", ".mp4": "video/mp4",
			".m4v": "video/mp4", ".webm": "video/webm", ".ogv": "video/ogg",
		}
		wantType := types[strings.ToLower(filepath.Ext(in.Name))]
		if err != nil || wantType == "" || in.Type != wantType || api.files[in.Name] == nil || in.Size != len(api.files[in.Name]) {
			t.Fatalf("invalid policy request: %+v (%v)", in, err)
		}
		api.requests = append(api.requests, "policy "+in.Name)
		url := "https://images.esa.io/uploads/" + in.Name
		if api.attachmentURL != "" {
			url = api.attachmentURL
		}
		if api.invalidURL {
			url = "not a URL"
		}
		if api.insecureURL {
			url = "http://images.esa.io/uploads/" + in.Name
		}
		endpoint := imageUploadURL
		if api.insecureEndpoint {
			endpoint = "http://storage.example.com/files?q=signed"
		}
		if api.failPolicy {
			status = http.StatusForbidden
		}
		payload = map[string]any{
			"attachment": map[string]string{"url": url, "endpoint": endpoint},
			"form":       map[string]string{"key": "stored/" + in.Name},
		}
	case upload:
		if r.Header.Get("Authorization") != "" {
			t.Fatal("esa credentials sent to storage")
		}
		file, info, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		name := info.Filename
		data, err := io.ReadAll(file)
		if err != nil || !bytes.Equal(data, api.files[name]) || r.FormValue("key") != "stored/"+name {
			t.Fatalf("invalid multipart upload: %q (%v)", name, err)
		}
		api.requests = append(api.requests, "upload "+name)
		status = http.StatusNoContent
		if api.redirect {
			status = http.StatusFound
			headers.Set("Location", "https://storage.example.com/redirected")
		} else if name == api.failUpload {
			status = http.StatusBadGateway
		} else if api.afterUpload != nil {
			api.afterUpload()
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

func TestImageUploadAndPost(t *testing.T) {
	const pictures = "![画像1](https://images.esa.io/uploads/a.png)\n![画像2](https://images.esa.io/uploads/b.png)"
	const old = "撮影前\n![既存](https://example.com/old.png)"
	const nextID = "153000123457"
	initial := entryBlock(entryID, old)
	other := "\n\n" + entryBlock("130000000000", "別のメモ")
	for _, tc := range []struct {
		name, action, text, id, want string
		existing                     bool
	}{
		{"images only", "add", "", entryID, entryBlock(entryID, pictures), false},
		{"new post", "add", "試合", entryID, entryBlock(entryID, "試合\n\n"+pictures), false},
		{"add collision", "add", "試合", nextID, entryBlock(nextID, "試合\n\n"+pictures) + "\n\n" + initial + other, true},
		{"append to entry", "edit", "", entryID, entryBlock(entryID, old+"\n\n"+pictures) + other, true},
		{"replace entry", "edit", "試合", entryID, entryBlock(entryID, "試合\n\n"+pictures) + other, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupImageCLI(t)
			reads := []string{searchRequest}
			check, write := searchRequest, createRequest
			if tc.existing {
				api.post = dailyPost(initial+other, "記録")
				reads = append(reads, getRequest)
				check, write = getRequest, updateRequest
			}
			args := []string{tc.action, "-t", entryID, "-d", day, "--json", "--image", filepath.Join(api.dir, "a.png"), "--image", filepath.Join(api.dir, "b.png")}
			if tc.text != "" {
				args = append(args, "--text", tc.text)
			}
			out, stderr := invoke(t, 0, args...)
			api.wantRequests(t, append(reads, "policy a.png", "upload a.png", "policy b.png", "upload b.png", check, write)...)
			if api.post["body_md"] != tc.want {
				t.Fatalf("body = %q, want %q", api.post["body_md"], tc.want)
			}
			revision := 1
			if tc.existing {
				revision = 2
			}
			want := map[string]any{
				"success": true, "action": tc.action, "post_number": float64(729), "post_url": testURL,
				"revision_number": float64(revision), "timestamp_id": tc.id, "entry_url": testURL + "#" + tc.id,
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(out), &got); err != nil || !reflect.DeepEqual(got, want) || stderr != "" {
				t.Fatalf("stdout=%q, stderr=%q", out, stderr)
			}
		})
	}
}

func TestImageAddByPostNumber(t *testing.T) {
	api := setupImageCLI(t)
	original := entryBlock("130000000000", "別のメモ")
	api.post = dailyPost(original, "手動")
	api.post["category"], api.post["revision_number"] = "日報/ラクガキ帳/2024/02/29", 9
	args := []string{"add", "-p", "729", "-t", entryID, "--image", filepath.Join(api.dir, "a.png")}
	checkJSONError(t, "最新版", 0, append(args, "--expected-revision=8")...)
	api.wantRequests(t, getRequest)

	api.requests = nil
	invoke(t, 0, append(args, "--expected-revision=9")...)
	api.wantRequests(t, getRequest, "policy a.png", "upload a.png", getRequest, updateRequest)
	want := map[string]any{
		"body_md":           entryBlock(entryID, "![画像1](https://images.esa.io/uploads/a.png)") + "\n\n" + original,
		"message":           "エントリ追加",
		"original_revision": map[string]any{"body_md": original, "number": float64(9), "user": "editor"},
	}
	if !reflect.DeepEqual(api.lastWrite, want) || !reflect.DeepEqual(api.post["tags"], []string{"手動"}) {
		t.Fatalf("patch=%v, post=%v", api.lastWrite, api.post)
	}
}

func TestImageEditByPostNumber(t *testing.T) {
	other := "\n\n" + entryBlock("130000000000", "別のメモ")
	original := strings.ReplaceAll(entryBlock(entryID, "元の本文")+other, "\n", "\r\n")
	setup := func(t *testing.T) (*imageTransport, []string) {
		t.Helper()
		api := setupImageCLI(t)
		api.post = dailyPost(original, "手動")
		api.post["category"], api.post["revision_number"] = "日報/ラクガキ帳/2024/02/29", 9
		api.post["updated_by"] = map[string]any{"screen_name": "editor"}
		return api, []string{"edit", "-p729", "--expected-revision=9", "-t", entryID, "--image", filepath.Join(api.dir, "a.png")}
	}
	t.Run("append to past post", func(t *testing.T) {
		api, args := setup(t)
		invoke(t, 0, args...)
		api.wantRequests(t, getRequest, "policy a.png", "upload a.png", getRequest, updateRequest)
		body := strings.ReplaceAll(entryBlock(entryID, "元の本文\n\n![画像1](https://images.esa.io/uploads/a.png)")+other, "\n", "\r\n")
		want := map[string]any{
			"body_md": body, "message": "エントリ修正",
			"original_revision": map[string]any{"body_md": original, "number": float64(9), "user": "editor"},
		}
		if !reflect.DeepEqual(api.lastWrite, want) || !reflect.DeepEqual(api.post["tags"], []string{"手動"}) {
			t.Fatalf("patch=%v, post=%v", api.lastWrite, api.post)
		}
	})
	t.Run("missing updater before upload", func(t *testing.T) {
		api, args := setup(t)
		delete(api.post, "updated_by")
		invoke(t, 1, args...)
		api.wantRequests(t, getRequest)
	})
	t.Run("updater changed during upload", func(t *testing.T) {
		api, args := setup(t)
		api.afterUpload = func() { api.post["updated_by"] = map[string]any{"screen_name": "other"} }
		invoke(t, 1, args...)
		api.wantRequests(t, getRequest, "policy a.png", "upload a.png", getRequest)
	})
	for _, tc := range []struct {
		field string
		value any
	}{
		{"revision_number", 10},
		{"category", "別の帳面/2024/02/29"},
	} {
		t.Run("before upload/"+tc.field, func(t *testing.T) {
			api, args := setup(t)
			api.post[tc.field] = tc.value
			invoke(t, 1, args...)
			api.wantRequests(t, getRequest)
		})
		t.Run("during upload/"+tc.field, func(t *testing.T) {
			api, args := setup(t)
			api.afterUpload = func() { api.post[tc.field] = tc.value }
			invoke(t, 1, args...)
			api.wantRequests(t, getRequest, "policy a.png", "upload a.png", getRequest)
		})
	}
}

func TestImageWithTextFile(t *testing.T) {
	api := setupImageCLI(t)
	name := "a,b(1).png"
	api.files[name] = api.files["a.png"]
	path := filepath.Join(api.dir, name)
	if err := os.WriteFile(path, api.files[name], 0600); err != nil {
		t.Fatal(err)
	}
	caption := filepath.Join(api.dir, "caption.md")
	if err := os.WriteFile(caption, []byte("観戦メモ\n"), 0600); err != nil {
		t.Fatal(err)
	}
	invoke(t, 0, "add", "-t", entryID, "-d", day, "--image="+path, "--text-file", caption)
	api.wantRequests(t, searchRequest, "policy "+name, "upload "+name, searchRequest, createRequest)
	if want := entryBlock(entryID, "観戦メモ\n\n![画像1](https://images.esa.io/uploads/a,b%281%29.png)"); api.post["body_md"] != want {
		t.Fatalf("got %q, want %q", api.post["body_md"], want)
	}
}

func TestRejectHTTPUploadClosesBody(t *testing.T) {
	setupNoRequests(t)
	reader, writer := io.Pipe()
	defer reader.Close()
	writer.Close()
	req, err := http.NewRequest(http.MethodPost, "http://storage.example.com", reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (esaTransport{stderr: io.Discard}).RoundTrip(req); err == nil {
		t.Fatal("accepted HTTP upload")
	}
	if _, err := reader.Read(make([]byte, 1)); err != io.ErrClosedPipe {
		t.Fatalf("request body still open: %v", err)
	}
}

func TestImageFailureDoesNotWrite(t *testing.T) {
	before := entryBlock(entryID, "元の本文")
	for _, name := range []string{
		"missing ID", "duplicate ID", "broken post", "empty name", "missing updater", "missing revision", "policy", "bad URL",
		"insecure endpoint", "insecure URL", "redirect", "second upload", "concurrent edit",
		"revision", "tags", "category", "post deleted", "concurrent creation", "search failed",
	} {
		t.Run(name, func(t *testing.T) {
			api := setupImageCLI(t)
			api.post = dailyPost(before)
			args := []string{"edit", "-t", entryID, "-d", day, "--image", filepath.Join(api.dir, "a.png")}
			requests := []string{searchRequest, "policy a.png", "upload a.png"}
			wantError := ""
			switch name {
			case "missing ID":
				api.post = dailyPost(entryBlock("130000000000", "別の時刻"))
				requests = requests[:1]
			case "duplicate ID":
				api.post = dailyPost(before + "\n\n" + before)
				requests = requests[:1]
			case "broken post":
				api.post = dailyPost("手書き")
				requests = requests[:1]
			case "missing updater":
				delete(api.post, "updated_by")
				wantError = "更新者"
				requests = requests[:1]
			case "missing revision":
				args[0] = "add"
				delete(api.post, "revision_number")
				wantError = "リビジョン"
				requests = requests[:1]
			case "empty name":
				args[0], api.post = "add", nil
				t.Setenv("ESA_POST_NAME", "")
				wantError = "ESA_POST_NAME"
				requests = requests[:1]
			case "policy":
				api.failPolicy = true
				requests = requests[:2]
			case "bad URL":
				api.invalidURL = true
				requests = requests[:2]
			case "insecure endpoint":
				api.insecureEndpoint = true
				requests = requests[:2]
				wantError = "HTTPS"
			case "insecure URL":
				api.insecureURL = true
				wantError = "画像1のURL"
			case "redirect":
				api.redirect = true
				wantError = "302"
			case "second upload":
				api.failUpload = "b.png"
				wantError = "画像2のアップロード"
				args = append(args, "--image", filepath.Join(api.dir, "b.png"))
				requests = append(requests, "policy b.png", "upload b.png")
			case "concurrent edit", "revision", "tags", "category", "post deleted":
				api.afterUpload = func() {
					switch name {
					case "concurrent edit":
						api.post["body_md"] = entryBlock(entryID, "他者が更新")
					case "revision":
						api.post["revision_number"] = 2
					case "tags":
						api.post["tags"] = []string{"別のタグ"}
					case "category":
						api.post["category"] = "別カテゴリ"
					case "post deleted":
						api.post = nil
					}
				}
				requests = append(requests, getRequest)
			case "concurrent creation":
				args[0], api.post = "add", nil
				api.afterUpload = func() { api.post = dailyPost(before) }
				requests = append(requests, searchRequest)
			case "search failed":
				args[0], api.post = "add", nil
				api.afterUpload = func() { api.searchStatus = 500 }
				requests = append(requests, searchRequest)
			}
			if api.post != nil {
				requests = append([]string{searchRequest, getRequest}, requests[1:]...)
			}
			_, stderr := invoke(t, 1, args...)
			api.wantRequests(t, requests...)
			if api.lastWrite != nil || stderr == "" || !strings.Contains(stderr, wantError) || strings.Contains(stderr, "q=signed") {
				t.Fatalf("write=%v, stderr=%q", api.lastWrite, stderr)
			}
		})
	}
}

func TestAppendImageAfterMarkdownBlock(t *testing.T) {
	for name, block := range map[string]string{
		"details": "<details>\n<summary>記録</summary>\n\n本文\n\n</details>",
		"table":   "| A | B |\n|---|---|\n| 1 | 2 |",
	} {
		t.Run(name, func(t *testing.T) {
			api := setupImageCLI(t)
			text := "観戦メモ\n\n" + block
			api.post = dailyPost(entryBlock(entryID, text))
			invoke(t, 0, "edit", "-d", day, "-t", entryID, "--image", filepath.Join(api.dir, "a.png"))
			want := entryBlock(entryID, text+"\n\n![画像1](https://images.esa.io/uploads/a.png)")
			if api.post["body_md"] != want {
				t.Fatalf("got %q, want %q", api.post["body_md"], want)
			}
		})
	}
}
