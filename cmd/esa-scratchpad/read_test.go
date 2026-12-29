package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestReadJSON(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("")
	api.post["revision_number"] = 17
	check := func(action string, want map[string]any, args ...string) {
		t.Helper()
		want["action"], want["success"] = action, true
		want["post_number"], want["post_url"], want["revision_number"] = float64(729), testURL, float64(17)
		out, stderr := invoke(t, 0, append([]string{action, "-p", "0729", "--json"}, args...)...)
		var got map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil || !reflect.DeepEqual(got, want) || stderr != "" {
			t.Fatalf("got %s stderr=%q, want %v", out, stderr, want)
		}
	}
	check("list", map[string]any{"entries": []any{}})
	const id = "000000000000"
	api.post["body_md"] = entryBlock(id, "")
	check("list", map[string]any{"entries": []any{map[string]any{
		"timestamp_id": id, "entry_url": testURL + "#" + id, "display_time": "00:00", "first_line": "",
	}}})
	check("get", map[string]any{
		"timestamp_id": id, "entry_url": testURL + "#" + id, "display_time": "00:00", "text": "",
	}, "--timestamp", id)
	api.wantRequests(t, getRequest, getRequest, getRequest)
}

func TestReadPlain(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost("")
	const header = "投稿 #729 (リビジョン 1): " + testURL + "\n"
	check := func(want string, args ...string) {
		t.Helper()
		out, stderr := invoke(t, 0, append(args, "-d", day)...)
		if out != header+want || stderr != "" {
			t.Fatalf("got %q stderr=%q, want %q", out, stderr, header+want)
		}
	}
	check("エントリはありません\n", "list")
	const body = "\n  記録  \n![写真](https://example.com/photo.jpg)"
	api.post["body_md"] = entryBlock("000000000000", "") + "\n\n" + entryBlock(entryID, body)
	const link = "  メモ: " + testURL + "#" + entryID + "\n"
	const midnightLink = "  メモ: " + testURL + "#000000000000\n"
	check("15:30  "+entryID+"  記録\n"+link+"00:00  000000000000  (本文なし)\n"+midnightLink, "list")
	check("15:30  "+entryID+"\n"+link+body+"\n", "get", "-t", entryID)
	check("00:00  000000000000\n"+midnightLink+"(本文なし)\n", "get", "-t", "000000000000")
}

func TestReadAfterAddAtJSTMidnight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		api := setupCLI(t)
		api.searchBody = `{"posts":[],"total_count":0}`
		time.Sleep(15 * time.Hour)
		invoke(t, 0, "add", "--text", "1件目")
		out, _ := invoke(t, 0, "add", "--text", "2件目", "--json")
		var added struct {
			ID  string `json:"timestamp_id"`
			URL string `json:"entry_url"`
		}
		if err := json.Unmarshal([]byte(out), &added); err != nil || added.ID != "000000000001" || added.URL != testURL+"#"+added.ID {
			t.Fatal(out)
		}
		api.requests = nil
		list, _ := invoke(t, 0, "list")
		get, _ := invoke(t, 0, "get", "-t", added.ID)
		if !strings.Contains(list, added.URL) || !strings.Contains(get, added.URL) ||
			!strings.HasSuffix(get, "2件目\n") || strings.Contains(get, "1件目") {
			t.Fatalf("list=%q get=%q", list, get)
		}
		api.wantRequests(t, getRequest, getRequest)
	})
}

func TestReadInvalidInputs(t *testing.T) {
	setupNoRequests(t)
	for _, number := range []string{"", "0", "-1", "+1", " 1", "1.0", "0x10", "9223372036854775808"} {
		checkJSONError(t, "記事番号", 0, "list", "--post-number="+number)
	}
	checkJSONError(t, "タイムスタンプID", 0, "get", "-t", "240000000000")
	checkJSONError(t, "日付", 0, "list", "--date", "2026-02-29")
}

func TestReadDayErrors(t *testing.T) {
	api := setupCLI(t)
	checkJSONError(t, "指定日付の投稿", 0, "list", "-d", day)
	api.post = dailyPost("invalid")
	checkJSONError(t, "本文パースエラー", 0, "list", "-d", day)
	api.wantRequests(t, searchRequest, searchRequest, getRequest)

	dir, err := stateDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "posts.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	api.requests = nil
	checkJSONError(t, "posts.json", 0, "list", "-d", day)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "relative")
	t.Setenv("USERPROFILE", "relative")
	checkJSONError(t, "絶対パス", 0, "get", "-t", entryID)
	api.wantRequests(t)
}

func TestPermalinkUsesPostURL(t *testing.T) {
	api := setupCLI(t)
	api.post = dailyPost(entryBlock(entryID, "記録"))
	api.post["url"] = "https://other.esa.io/posts/729?x=y#old"
	out, _ := invoke(t, 0, "get", "-p", "729", "-t", entryID, "--json")
	if !strings.Contains(out, `"entry_url": "https://other.esa.io/posts/729?x=y#153000123456"`) {
		t.Fatal(out)
	}
	api.post["url"] = ""
	out, _ = invoke(t, 0, "get", "-p", "729", "-t", entryID, "--json")
	if !strings.Contains(out, `"entry_url": ""`) || strings.Contains(out, "#"+entryID) {
		t.Fatal(out)
	}
}

func TestReadEscapesTerminalControlsOnlyInPlainOutput(t *testing.T) {
	api := setupCLI(t)
	const text = "観戦\x1b[2J\x07\u009b\u202eメモ\n\t次の行"
	api.post = dailyPost(entryBlock(entryID, text))
	for _, args := range [][]string{{"list", "-p", "729"}, {"get", "-p", "729", "-t", entryID}} {
		out, _ := invoke(t, 0, args...)
		if strings.ContainsAny(out, "\x1b\x07\u009b\u202e") || !strings.Contains(out, "観戦") || !strings.Contains(out, "メモ") {
			t.Fatalf("unsafe or missing text in %q", out)
		}
		if args[0] == "get" && !strings.Contains(out, "\n\t次の行") {
			t.Fatalf("lost markdown layout: %q", out)
		}
	}
	out, _ := invoke(t, 0, "get", "-p", "729", "-t", entryID, "--json")
	var got struct{ Text string }
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Text != text {
		t.Fatalf("JSON text changed: %q", out)
	}
}
