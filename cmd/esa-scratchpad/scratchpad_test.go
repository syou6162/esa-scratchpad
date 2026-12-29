package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	day      = "2026-05-18"
	category = "日報/ラクガキ帳/2026/05/18"
	entryID  = "153000123456"
)

// 既存記事のアンカーと区切りを含む保存形式を期待値にする。
func entryBlock(id, text string) string {
	return fmt.Sprintf(`<a id="%s" href="#%s">%s:%s</a> %s`, id, id, id[:2], id[2:4], text) + "\n\n---"
}

func dailyPost(body string, tags ...string) map[string]any {
	return map[string]any{
		"number": 729, "url": testURL, "revision_number": 1, "category": category,
		"name": "既存のメモ", "body_md": body, "tags": tags,
		"updated_by": map[string]any{"screen_name": "editor", "name": "表示名"},
	}
}

func TestDailyPostLifecycle(t *testing.T) {
	api := setupCLI(t)
	const first = "画像メモ\n![写真](https://example.com/photo.jpg)"
	const secondID = "153000123457"
	initial := entryBlock(entryID, first)
	added := entryBlock(secondID, "追加") + "\n\n" + initial
	edited := entryBlock(secondID, "修正\n・続き") + "\n\n" + initial
	restored := entryBlock(entryID, "再追加")
	tags := []any{"月曜日"}
	updates := func(body, message string) map[string]any {
		return map[string]any{"body_md": body, "message": message}
	}
	create := map[string]any{"name": "ラクガキ帳", "category": category, "body_md": initial, "tags": tags, "message": "新規作成", "wip": false}
	for i, step := range []struct {
		args  []string
		id    string
		write map[string]any
		body  string
	}{
		{[]string{"add", "-t", entryID, "--text", "  " + first + "\n"}, entryID, create, initial},
		{[]string{"add", "-t", entryID, "--text", "追加"}, secondID, updates(added, "エントリ追加"), added},
		{[]string{"edit", "--timestamp", secondID, "--text", "修正\n・続き"}, secondID, updates(edited, "エントリ修正"), edited},
		{[]string{"rename", "--name", "今日のメモ"}, "", map[string]any{"name": "今日のメモ", "message": "タイトル変更"}, edited},
		{[]string{"delete", "-t", secondID}, secondID, updates(initial, "エントリ削除"), initial},
		{[]string{"delete", "-t", entryID}, entryID, updates("", "エントリ削除"), ""},
		{[]string{"add", "-t", entryID, "--text", "再追加"}, entryID, updates(restored, "エントリ追加"), restored},
	} {
		read, method := getRequest, updateRequest
		if api.post == nil {
			read, method = searchRequest, createRequest
		}
		if method == updateRequest && step.args[0] != "rename" {
			step.write["original_revision"] = map[string]any{"body_md": api.post["body_md"], "number": float64(i), "user": "editor"}
		}
		api.requests = nil
		out, errs := invoke(t, 0, append(step.args, "--date", day, "--json")...)
		api.wantRequests(t, read, method)
		if api.query != `on:"`+category+`"` {
			t.Fatalf("%v searched %q", step.args, api.query)
		}
		if !reflect.DeepEqual(api.lastWrite, step.write) || api.post["body_md"] != step.body {
			t.Fatalf("%v wrote %#v, want %#v; stored body %q", step.args, api.lastWrite, step.write, api.post["body_md"])
		}
		want := map[string]any{"success": true, "post_number": float64(729), "post_url": testURL, "action": step.args[0], "revision_number": float64(i + 1)}
		if step.args[0] == "add" || step.args[0] == "edit" {
			want["entry_url"] = testURL + "#" + step.id
		}
		if step.id != "" {
			want["timestamp_id"] = step.id
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil || !reflect.DeepEqual(got, want) || errs != "" {
			t.Fatalf("%v returned %q, stderr %q, want %v", step.args, out, errs, want)
		}
	}
	if api.post["name"] != "今日のメモ" {
		t.Fatalf("title lost: %v", api.post)
	}
}

func TestInsertAfterMultipleCollisions(t *testing.T) {
	api := setupCLI(t)
	top := entryBlock("180000000000", "夕方")
	rest := entryBlock("153000123457", "二つ目") + "\n\n" + entryBlock(entryID, "一つ目")
	api.post = dailyPost(strings.ReplaceAll(top+"\n\n"+rest, "\n", "\r"), "記録")
	out, _ := invoke(t, 0, "add", "--text=--help", "-t", entryID, "-d", day, "--json")
	want := strings.ReplaceAll(top+"\n\n"+entryBlock("153000123458", "--help")+"\n\n"+rest, "\n", "\r")
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil || got["timestamp_id"] != "153000123458" || got["entry_url"] != testURL+"#153000123458" ||
		api.post["body_md"] != want || !reflect.DeepEqual(api.post["tags"], []string{"記録"}) {
		t.Fatalf("unexpected insertion: %s, post=%v", out, api.post)
	}
}

func TestRenameAndDeleteOutput(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("手書きの本文", "タグ")
	out, _ := invoke(t, 0, "rename", "--name", "ｶﾀｶﾅ", "-d", day)
	if out != "✓ タイトルを変更しました\n  投稿: "+testURL+"\n" || api.post["body_md"] != "手書きの本文" {
		t.Fatalf("rename: %q, post=%v", out, api.post)
	}
	api.post = dailyPost(entryBlock(entryID, "最後の1件"))
	out, _ = invoke(t, 0, "delete", "-t", entryID, "-d", day)
	if out != "✓ エントリを削除しました\n  投稿: "+testURL+"\n  タイムスタンプ: 15:30\n" || api.post["body_md"] != "" {
		t.Fatalf("delete: %q, post=%v", out, api.post)
	}
}

func TestJSTMidnightAndTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		api := setupCLI(t)
		// synctestの時計の開始時刻は2000-01-01 00:00 UTC。
		time.Sleep(15*time.Hour - time.Microsecond)
		for _, tc := range []struct{ date, id, weekday string }{
			{"2000/01/01", "235959999999", "土曜日"},
			{"2000/01/02", "000000000000", "日曜日"},
		} {
			api.post = nil
			invoke(t, 0, "add", "--text", "境界")
			if api.post["category"] != "日報/ラクガキ帳/"+tc.date || api.post["body_md"] != entryBlock(tc.id, "境界") || !reflect.DeepEqual(api.post["tags"], []any{tc.weekday}) {
				t.Fatalf("at %v: post=%v", time.Now(), api.post)
			}
			if api.timeout != time.Minute {
				t.Fatalf("request timeout = %s, want 1m", api.timeout)
			}
			time.Sleep(time.Microsecond)
		}
	})
}

func TestFileAndFlagOverrides(t *testing.T) {
	api := setupCLI(t)
	t.Setenv("ESA_POST_NAME", "別の名前")
	file := filepath.Join(t.TempDir(), "入力.md")
	const text = "添付メモ\n| A | B |\n|---|---|\n| a | b |"
	if err := os.WriteFile(file, []byte("　"+text+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out, errs := invoke(t, 0, "add", "--text-file", file, "-d2024-02-29", "-c=Team Notes/日報", "-t"+entryID)
	api.wantRequests(t, searchRequest, createRequest)
	want := map[string]any{"name": "別の名前", "category": "Team Notes/日報/2024/02/29", "body_md": entryBlock(entryID, text), "tags": []any{"木曜日"}, "message": "新規作成", "wip": false}
	if api.query != `on:"Team Notes/日報/2024/02/29"` || !reflect.DeepEqual(api.lastWrite, want) {
		t.Fatalf("query=%q, post=%v", api.query, api.lastWrite)
	}
	if out != "✓ エントリを投稿しました\n  投稿: "+testURL+"\n  タイムスタンプ: 15:30\n  メモ: "+testURL+"#"+entryID+"\n" || errs != "" {
		t.Fatalf("out=%q, err=%q", out, errs)
	}
}

func TestDailyUpdateCRLFFile(t *testing.T) {
	const otherID = "130000000000"
	const text = "日次集計\n1行目\n\n2行目"
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	file := filepath.Join(t.TempDir(), "memo.md")
	if err := os.WriteFile(file, []byte(crlf(text+"\n")), 0600); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"add", "edit"} {
		t.Run(action, func(t *testing.T) {
			api := setupCLI(t)
			other := entryBlock(otherID, "別のメモ")
			before := other
			if action == "edit" {
				before = entryBlock(entryID, "元の本文") + "\n\n" + other
			}
			api.post = dailyPost(crlf(before), "月曜日")
			invoke(t, 0, action, "-d", day, "-t", entryID, "--text-file", file)
			if want := crlf(entryBlock(entryID, text) + "\n\n" + other); api.post["body_md"] != want {
				t.Errorf("body = %q, want %q", api.post["body_md"], want)
			}
			out, _ := invoke(t, 0, "get", "-p729", "-t", entryID, "--json")
			var got struct{ Text string }
			if err := json.Unmarshal([]byte(out), &got); err != nil || got.Text != text {
				t.Fatalf("get = %s, want text %q", out, text)
			}
		})
	}
}

func TestDailyUpdateHandwrittenMarkdown(t *testing.T) {
	const id = "130000000000"
	const table = "表\nA|B\n---|---\n1|2"
	for _, tc := range []struct{ name, suffix, retained string }{
		{"no separator", "", ""},
		{"final newline", "\n", ""},
		{"blank line", "\n\n", "\n"},
		{"separator", "\n\n---", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupCLI(t)
			raw := strings.TrimSuffix(entryBlock(entryID, table), "\n\n---") + tc.suffix
			api.post = dailyPost(raw, "月曜日")
			invoke(t, 0, "add", "-d", day, "-t", id, "--text", "追加")
			want := entryBlock(entryID, table+tc.retained) + "\n\n" + entryBlock(id, "追加")
			if api.post["body_md"] != want {
				t.Fatalf("body = %q, want %q", api.post["body_md"], want)
			}
		})
	}
	t.Run("mixed line endings", func(t *testing.T) {
		api := setupCLI(t)
		other := strings.ReplaceAll(entryBlock(entryID, "そのまま")+"\n\n", "\n", "\r\n")
		api.post = dailyPost(other+entryBlock(id, table), "月曜日")
		invoke(t, 0, "edit", "-d", day, "-t", id, "--text", "変更\n続き")
		if want := other + entryBlock(id, "変更\n続き"); api.post["body_md"] != want {
			t.Fatalf("body = %q, want %q", api.post["body_md"], want)
		}
	})
}

func TestEditExistingMarkdown(t *testing.T) {
	api := setupCLI(t)
	const keep = "昼のメモ\n- 詳細  "
	earlier := entryBlock("130000000000", keep)
	api.post = dailyPost(strings.ReplaceAll(earlier+"\n\n---\n\n"+entryBlock(entryID, "編集前"), "\n", "\r\n"), "記録", "火曜日")
	file := filepath.Join(t.TempDir(), "修正.txt")
	if err := os.WriteFile(file, []byte("変更後\n- 項目\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out, _ := invoke(t, 0, "edit", "--date", day, "--text-file", file, "--timestamp", entryID)
	api.wantRequests(t, searchRequest, getRequest, updateRequest)
	want := strings.ReplaceAll(earlier+"\n\n---\n\n"+entryBlock(entryID, "変更後\n- 項目"), "\n", "\r\n")
	if api.post["body_md"] != want || !reflect.DeepEqual(api.post["tags"], []string{"記録", "火曜日"}) {
		t.Fatalf("post=%#v", api.post)
	}
	if out != "✓ エントリを修正しました\n  投稿: "+testURL+"\n  タイムスタンプ: 15:30\n  メモ: "+testURL+"#"+entryID+"\n" {
		t.Fatal(out)
	}
}

func TestNoWriteOnBadTarget(t *testing.T) {
	valid := entryBlock(entryID, "元のメモ")
	for _, tc := range []struct {
		name, body, want string
		args             []string
	}{
		{"no edit post", "", "指定日付", []string{"edit", "-t", entryID, "--text", "更新"}},
		{"no delete post", "", "指定日付", []string{"delete", "-t", entryID}},
		{"no rename post", "", "指定日付", []string{"rename", "--name", "名前"}},
		{"missing edit ID", valid, "エントリが見つかりません", []string{"edit", "-t", "000000000000", "--text", "更新"}},
		{"missing delete ID", valid, "エントリが見つかりません", []string{"delete", "-t", "000000000000"}},
		{"no later ID", entryBlock("235959999999", "日付の末尾"), "採番", []string{"add", "-t", "235959999999", "--text", "追加"}},
		{"invalid timestamp", entryBlock("999999000000", "壊れたID"), "本文パース", []string{"add", "--text", "新規"}},
		{"handwritten add", valid + "\n\n手書き段落", "本文パース", []string{"add", "--text", "新規"}},
		{"handwritten edit", valid + "\n\n手書き段落", "本文パース", []string{"edit", "-t", entryID, "--text", "更新"}},
		{"handwritten delete", valid + "\n\n手書き段落", "本文パース", []string{"delete", "-t", entryID}},
		{"duplicate edit ID", valid + "\n\n" + valid, "重複", []string{"edit", "-t", entryID, "--text", "更新"}},
		{"duplicate delete ID", valid + "\n\n" + valid, "重複", []string{"delete", "-t", entryID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := setupCLI(t)
			if tc.body != "" {
				api.post = dailyPost(tc.body)
			}
			_, errs := invoke(t, 1, append(tc.args, "-d", day)...)
			if tc.body != "" {
				api.wantRequests(t, searchRequest, getRequest)
			} else {
				api.wantRequests(t, searchRequest)
			}
			if !strings.Contains(errs, tc.want) {
				t.Fatalf("error %q should contain %q", errs, tc.want)
			}
		})
	}
}

func TestDailyUpdatePreservesTags(t *testing.T) {
	for _, tc := range []struct {
		name string
		tags []string
	}{
		{"empty list", []string{}},
		{"without weekday", []string{"記録"}},
		{"existing weekday", []string{"火曜日", "記録"}},
		{"unknown tags", nil},
	} {
		for _, args := range [][]string{
			{"add", "--text", "追加"},
			{"edit", "-t", entryID, "--text", "更新"},
			{"delete", "-t", entryID},
			{"upsert", "--match-line", "新規", "--text", "新規"},
			{"upsert", "--match-line", "記録", "--text", "記録\n更新"},
		} {
			t.Run(tc.name+"/"+strings.Join(args, " "), func(t *testing.T) {
				api := setupCLI(t)
				api.post = dailyPost(entryBlock(entryID, "記録"), tc.tags...)
				invoke(t, 0, append(args, "-d", day)...)
				api.wantRequests(t, searchRequest, getRequest, updateRequest)
				if _, sent := api.lastWrite["tags"]; sent || !reflect.DeepEqual(api.post["tags"], tc.tags) {
					t.Fatalf("patch=%v, tags=%v, want unchanged %v", api.lastWrite, api.post["tags"], tc.tags)
				}
			})
		}
	}
}
