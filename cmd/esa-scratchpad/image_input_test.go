package main

import (
	"bytes"
	"encoding/binary"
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
		{"empty VP8L", "ヘッダー", 0, []string{"add", "--image", write("empty.webp", []byte("RIFF\x0c\x00\x00\x00WEBPVP8L\x00\x00\x00\x00"))}},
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

func TestWebPChunks(t *testing.T) {
	// 1x1のVP8フレーム。チャンクの長さに偶数境界のパディングは含めない。
	chunk := func(id, payload string) string {
		header := binary.LittleEndian.AppendUint32([]byte(id), uint32(len(payload)))
		if len(payload)%2 != 0 {
			payload += "\x00"
		}
		return string(header) + payload
	}
	const vp8 = "\x30\x01\x00\x9d\x01\x2a\x01\x00\x01\x00\x02\x00\x34\x25\xa4\x00\x03\x70\x00\xfe\xfb\xfd\x50\x00"
	still := chunk("VP8 ", vp8)
	extended := chunk("VP8X", string(make([]byte, 10)))
	animation := chunk("VP8X", "\x02"+string(make([]byte, 9))) + chunk("ANIM", string(make([]byte, 6)))
	frame := string(make([]byte, 16))
	for _, tc := range []struct {
		name, chunks string
		want         bool
	}{
		{"lossy", still, true},
		{"extended with padding", extended + chunk("JUNK", "a") + still, true},
		{"animated", animation + chunk("ANMF", frame+still) + chunk("ANMF", frame+still), true},
		{"short VP8X", chunk("VP8X", "short") + still, false},
		{"duplicate VP8X", extended + extended + still, false},
		{"VP8X in frame", animation + chunk("ANMF", frame+extended+still), false},
		{"empty extended", extended, false},
		{"animation without flag", extended + animation[18:] + chunk("ANMF", frame+still), false},
		{"duplicate animation header", animation + animation[18:] + chunk("ANMF", frame+still), false},
		{"short animation header", animation[:18] + chunk("ANIM", "abc") + chunk("ANMF", frame+still), false},
		{"short frame header", animation + chunk("ANMF", "ab"), false},
		{"odd frame length", animation + chunk("ANMF", frame+still+"x"), false},
		{"empty frame", animation + chunk("ANMF", frame), false},
		{"truncated frame", animation + chunk("ANMF", frame+still[:10]), false},
		{"missing animation header", animation[:18] + chunk("ANMF", frame+still), false},
		{"duplicate still image", still + still, false},
		{"duplicate lossless image", still + chunk("VP8L", "/\x00\x00\x00\x00a"), false},
		{"no VP8 data", chunk("VP8 ", vp8[:10]), false},
		{"bad VP8 start", chunk("VP8 ", vp8[:3]+"bad"+vp8[6:]), false},
		{"zero width", chunk("VP8 ", vp8[:6]+"\x00"+vp8[7:]), false},
		{"zero height", chunk("VP8 ", vp8[:8]+"\x00"+vp8[9:]), false},
		{"no VP8L data", chunk("VP8L", "/\x00\x00\x00\x00"), false},
		{"bad VP8L signature", chunk("VP8L", "?\x00\x00\x00\x00a"), false},
		{"bad VP8L version", chunk("VP8L", "/\x00\x00\x00\x20a"), false},
		{"overflowing length", extended + "VP8L\xff\xff\xff\xff", false},
		{"truncated last chunk", still + "EXIF", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(chunk("RIFF", "WEBP"+tc.chunks))
			if got := matchesImageFormat(bytes.NewReader(data), int64(len(data)), "webp"); got != tc.want {
				t.Fatalf("matchesImageFormat() = %v, want %v", got, tc.want)
			}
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
	for _, magic := range []string{"RIFF", "WEBP"} {
		invalid := bytes.Replace(webp, []byte(magic), []byte("????"), 1)
		if matchesImageFormat(bytes.NewReader(invalid), int64(len(invalid)), "webp") {
			t.Fatalf("accepted WebP without %s", magic)
		}
	}
	for name, data := range map[string][]byte{"a.JPG": jpg.Bytes(), "b.jpeg": jpg.Bytes(), "c.gif": anim.Bytes(), "d.webp": webp} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := stageAttachment(t.TempDir(), 0, attachment{path: file, kind: imageAttachment, number: 1}); err != nil {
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
	if _, err := stageAttachment(dir, 0, attachment{path: file, kind: imageAttachment, number: 1}); err != nil {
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
