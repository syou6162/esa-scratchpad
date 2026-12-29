package main

import (
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/syou6162/esa-go/esa"
)

func TestImageUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"missing path":        {"add", "--image"},
		"consumes help":       {"add", "--image", "--help"},
		"consumes option":     {"edit", "-t", entryID, "--image", "--json"},
		"missing second path": {"add", "--image", "a.png", "--image"},
		"edit without ID":     {"edit", "--image", "a.png"},
		"delete":              {"delete", "-t", entryID, "--image", "a.png"},
		"rename":              {"rename", "--name", "日記", "--image", "a.png"},
	} {
		t.Run(name, func(t *testing.T) {
			setupNoRequests(t)
			if _, stderr := invoke(t, 2, args...); stderr == "" {
				t.Fatal("missing usage error")
			}
		})
	}
}

func TestImageInputErrors(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	valid := write("朝,昼.PnG", pngData.Bytes())
	large := write("large.png", pngData.Bytes())
	if err := os.Truncate(large, esa.MaxUploadFileSize+1); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "folder.png")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.png")
	for _, tc := range []struct {
		name, want string
		issues     int
		args       []string
	}{
		{"empty path", "画像", 0, []string{"add", "--text", "写真", "--image="}},
		{"missing file", "missing.png", 0, []string{"add", "--image", missing}},
		{"directory", "通常ファイル", 0, []string{"edit", "-t", entryID, "--image", folder}},
		{"empty file", "空", 0, []string{"add", "--image", write("empty.png", nil)}},
		{"over 50 MiB", "50 MiB", 0, []string{"add", "--image", large}},
		{"unsupported type", "画像ファイル", 0, []string{"add", "--image", write("photo.bmp", pngData.Bytes())}},
		{"missing extension", "画像ファイル", 0, []string{"add", "--image", write("photo", pngData.Bytes())}},
		{"newline in name", "画像ファイル", 0, []string{"add", "--image", filepath.Join(dir, "a\nb.png")}},
		{"mismatched type", "一致", 0, []string{"add", "--image", write("photo.jpg", pngData.Bytes())}},
		{"text as image", "一致", 0, []string{"edit", "-t", entryID, "--image", write("text.png", []byte("メモ"))}},
		{"truncated png", "ヘッダー", 0, []string{"add", "--image", write("truncated.png", pngData.Bytes()[:8])}},
		{"truncated webp", "ヘッダー", 0, []string{"add", "--image", write("truncated.webp", []byte("RIFF"))}},
		{"ambiguous entry", "バリデーション", 1, []string{"add", "--image", valid, "--text", "写真\n" + `<a id="153000123456" href="#153000123456">15:30</a> 別のメモ`}},
		// カンマを含む1枚目を受理し、2枚目で止まっていること。
		{"second missing", "画像2", 0, []string{"add", "--image", valid, "--image", missing}},
		{"invalid text", "バリデーション", 1, []string{"add", "--image", valid, "--text", "**写真**"}},
		{"blank text", "空", 0, []string{"edit", "-t", entryID, "--image", valid, "--text="}},
		{"both inputs", "同時", 0, []string{"add", "--image", valid, "--text", "写真", "--text-file", missing}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupNoRequests(t)
			checkJSONError(t, tc.want, tc.issues, tc.args...)
		})
	}
}

func TestImageHeaders(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 1, 1))
	var jpg, anim bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&anim, img, nil); err != nil {
		t.Fatal(err)
	}
	// 1x1の可逆圧縮WebP。
	webp := []byte("RIFF\x1a\x00\x00\x00WEBPVP8L\x0e\x00\x00\x00/\x00\x00\x00\x00\x07\x10\x11\xfd\x0fDD\xff\x03")
	if matchesImageFormat(bytes.NewReader(webp), int64(len(webp)-1), "webp") {
		t.Fatal("accepted WebP with mismatched RIFF length")
	}
	for name, data := range map[string][]byte{"a.JPG": jpg.Bytes(), "b.jpeg": jpg.Bytes(), "c.gif": anim.Bytes(), "d.webp": webp} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := stageImage(t.TempDir(), 0, file); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestImageSizeLimit(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "boundary.png")
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(file, esa.MaxUploadFileSize); err != nil {
		t.Fatal(err)
	}
	if _, err := stageImage(dir, 0, file); err != nil {
		t.Fatal(err)
	}
}

func TestTextOnlyNeedsNoTemporaryFiles(t *testing.T) {
	api := setupCLI(t)
	dir := filepath.Join(t.TempDir(), "missing", "tmp")
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, dir)
	}
	invoke(t, 0, "add", "--text", "メモ")
	api.wantRequests(t, searchRequest, createRequest)
}
