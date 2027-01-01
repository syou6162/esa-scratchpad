package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAddImageAfterConsecutiveTimestampCollisions(t *testing.T) {
	api := setupImageCLI(t)
	// 元の時刻と直後の3件が使用済み。並び順と表の区切り行は変更しない。
	before := strings.Join([]string{
		entryBlock("153000123457", "表\nA|B\n---|---\n1|2\n"),
		entryBlock(entryID, "メモ"),
		entryBlock("153000123459", "写真"),
		entryBlock("153000123458", "記録"),
	}, "\n\n")
	before = strings.ReplaceAll(before, "\n", "\r\n")
	api.post = dailyPost(before, "記録")
	invoke(t, 0, "add", "-d", day, "-t", entryID, "--image", filepath.Join(api.dir, "a.png"))
	api.wantRequests(t, searchRequest, getRequest, "policy a.png", "upload a.png", getRequest, updateRequest)

	added := entryBlock("153000123460", "![画像1](https://images.esa.io/uploads/a.png)")
	want := map[string]any{
		"body_md":           strings.ReplaceAll(added+"\n\n", "\n", "\r\n") + before,
		"message":           "エントリ追加",
		"original_revision": map[string]any{"body_md": before, "number": float64(1), "user": "editor"},
	}
	if !reflect.DeepEqual(api.lastWrite, want) {
		t.Fatalf("PATCH = %#v, want %#v", api.lastWrite, want)
	}
}

func TestAddImageStopsOnSearch404AfterUpload(t *testing.T) {
	api := setupImageCLI(t)
	api.afterUpload = func() { api.searchStatus = 404 }
	invoke(t, 1, "add", "-d", day, "-t", entryID, "--image", filepath.Join(api.dir, "a.png"))
	api.wantRequests(t, searchRequest, "policy a.png", "upload a.png", searchRequest)
}
