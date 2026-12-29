package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ヘルプ表示・入力エラー時は記事検索も行わない。
func setupNoRequests(t *testing.T) {
	t.Helper()
	api := setupCLI(t)
	t.Cleanup(func() {
		if n := len(api.requests); n != 0 {
			t.Errorf("unexpected HTTP requests: %d", n)
		}
	})
}

func TestCLIHelp(t *testing.T) {
	t.Run("command list", func(t *testing.T) {
		setupNoRequests(t)
		out, stderr := invoke(t, 0, "help")
		top, _ := invoke(t, 0, "--help")
		if out != top || stderr != "" {
			t.Fatalf("help=%q stderr=%q, want --help output %q", out, stderr, top)
		}
		for _, command := range []string{"add", "upsert", "edit", "delete", "rename", "list", "get", "get-post", "list-tags", "list-allowed-tags", "add-tag", "remove-tag", "list-revisions", "get-revision", "rollback"} {
			if !strings.Contains(out, command) {
				t.Errorf("missing %s in %q", command, out)
			}
		}
	})
	for _, tc := range []struct {
		command, flag, want string
	}{
		{"add", "--help", "--text-file"},
		{"upsert", "--help", "--match-line"},
		{"edit", "-h", "--timestamp"},
		{"delete", "--help", "--timestamp"},
		{"rename", "-h", "--name"},
		{"list", "-h", "--post-number"},
		{"get", "--help", "--timestamp"},
		{"get-post", "--help", "--post-number"},
		{"list-revisions", "-h", "--per-page"},
		{"get-revision", "--help", "--revision-number"},
		{"rollback", "--help", "--expected-revision"},
		{"list-tags", "-h", "--post-number"},
		{"list-allowed-tags", "--help", "--json"},
		{"add-tag", "-h", "--tag"},
		{"remove-tag", "--help", "--tag"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			setupNoRequests(t)
			if err := os.Unsetenv("ESA_SCRATCHPAD_ACCESS_TOKEN"); err != nil {
				t.Fatal(err)
			}
			out, stderr := invoke(t, 0, tc.command, tc.flag)
			alias, aliasErr := invoke(t, 0, "help", tc.command)
			if !strings.Contains(out, tc.want) || out != alias || stderr != "" || aliasErr != "" {
				t.Errorf("expected matching help including %q, got %q and %q, stderr=%q %q", tc.want, out, alias, stderr, aliasErr)
			}
		})
	}
}

func TestCLIUsageErrors(t *testing.T) {
	const id = "153000123456"
	for name, args := range map[string][]string{
		"no command":                {},
		"get without ID":            {"get", "--post-number", "729"},
		"timestamp on full post":    {"get-post", "-t", id},
		"guard on read":             {"get-post", "-p729", "--expected-revision=1"},
		"date and post":             {"get-post", "-p729", "-d", day},
		"rename date and post":      {"rename", "--name", "題", "-p729", "-d", day},
		"guard without post":        {"rename", "--name", "題", "--expected-revision=1"},
		"guard on date":             {"add-tag", "--tag", "卓球", "-d", day, "--expected-revision=1"},
		"duplicate guard":           {"remove-tag", "--tag", "卓球", "-p729", "--expected-revision=1", "--expected-revision=2"},
		"list with timestamp":       {"list", "-t", id},
		"get with text":             {"get", "--text", "修正", "-t", id},
		"get with image":            {"get", "-t", id, "--image", "photo.png"},
		"duplicate post":            {"list", "--post-number", "729", "-p", "730"},
		"conflicting targets":       {"list", "-d", day, "--post-number", "729"},
		"get conflicting targets":   {"get", "-t", id, "-p", "729", "--date", day},
		"post consumes flag":        {"list", "-p", "--json"},
		"add two targets":           {"add", "-p", "729", "-d", day, "--text", "追加"},
		"upsert two targets":        {"upsert", "-p729", "--date", day, "--match-line", "定期", "--text", "定期"},
		"edit two targets":          {"edit", "-p729", "-d", day, "-t", id, "--text", "修正"},
		"delete two targets":        {"delete", "-p729", "-d", day, "-t", id},
		"edit guard with date":      {"edit", "-d", day, "-t", id, "--text", "題", "--expected-revision=1"},
		"delete guard no post":      {"delete", "-t", id, "--expected-revision=1"},
		"edit by number no ID":      {"edit", "-p729", "--text", "本文"},
		"delete by number no ID":    {"delete", "-p729"},
		"add missing tag":           {"add-tag", "-p", "729"},
		"remove missing tag":        {"remove-tag"},
		"duplicate tag":             {"add-tag", "--tag", "卓球", "--tag", "記録"},
		"tag consumes flag":         {"remove-tag", "--tag", "--json"},
		"wrong target flags":        {"remove-tag", "--tag", "卓球", "-p", "729", "-d", day},
		"local list with post":      {"list-allowed-tags", "-p", "729"},
		"local list with date":      {"list-allowed-tags", "-d", day},
		"local list with prefix":    {"list-allowed-tags", "-c", "別"},
		"tag on list":               {"list-tags", "--tag", "卓球"},
		"tag on write":              {"add", "--tag", "卓球", "--text", "テスト"},
		"tag with entry":            {"add-tag", "--tag", "卓球", "-t", id},
		"missing revision":          {"get-revision", "-p", "729"},
		"duplicate revision":        {"get-revision", "-r", "7", "--revision-number", "7"},
		"unexpected revision":       {"list-revisions", "-r", "7"},
		"post and date on history":  {"list-revisions", "-d", day, "-p", "729"},
		"post and date on revision": {"get-revision", "-r", "7", "-d", day, "-p", "729"},
		"page consumes flag":        {"list-revisions", "--page", "--json"},
		"per-page consumes flag":    {"list-revisions", "--per-page", "-p", "729"},
		"revision consumes flag":    {"get-revision", "-r", "--json"},
		"pagination on single":      {"get-revision", "-r", "7", "--page", "1"},
		"revision on get":           {"get", "-t", id, "-r", "7"},
		"write flag on revision":    {"get-revision", "-r", "7", "--text", "書換"},
		"unknown command":           {"unknown"},
		"edit without ID":           {"edit", "--text", "メモ"},
		"delete without ID":         {"delete"},
		"rename without name":       {"rename"},
		"irrelevant name":           {"add", "--name", "メモ"},
		"irrelevant text":           {"delete", "-t", id, "--text", "メモ"},
		"duplicate option":          {"add", "--text", "A", "--text", "B"},
		"duplicate alias":           {"delete", "-t", id, "--timestamp", id},
		"unexpected argument":       {"add", "--json", "extra"},
		"text consumes help":        {"edit", "-t", id, "--text", "--help"},
		"text consumes json":        {"add", "--text", "--json"},
		"date consumes help":        {"add", "--text", "A", "--date", "-h"},
		"prefix consumes help":      {"delete", "-t", id, "-c", "--help"},
		"empty shorthand prefix":    {"add", "-c=", "--text", "メモ"},
		"invalid UTF-8":             {"add", "--text", "\xff"},
	} {
		t.Run(name, func(t *testing.T) {
			setupNoRequests(t)
			if _, stderr := invoke(t, 2, args...); stderr == "" {
				t.Error("expected a usage error on stderr")
			}
		})
	}
}

func checkJSONError(t *testing.T, want string, issues int, args ...string) {
	t.Helper()
	_, stderr := invoke(t, 1, append(args, "--json")...)
	var got struct {
		Success *bool
		Action  string
		Error   string
		Issues  []string
	}
	if err := json.Unmarshal([]byte(stderr), &got); err != nil {
		t.Fatalf("invalid JSON on stderr %q: %v", stderr, err)
	}
	if got.Success == nil || *got.Success || got.Action != args[0] ||
		!strings.Contains(got.Error, want) || len(got.Issues) != issues {
		t.Errorf("stderr=%s, want %s error containing %q and %d issues", stderr, args[0], want, issues)
	}
}

func TestCLIInputErrors(t *testing.T) {
	const id = "153000123456"
	dir := t.TempDir()
	badFile := filepath.Join(dir, "invalid.txt")
	if err := os.WriteFile(badFile, []byte{0xff}, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, want string
		issues     int
		args       []string
	}{
		{"missing text", "指定されていません", 0, []string{"add"}},
		{"blank text", "空", 0, []string{"edit", "-t", id, "--text", "　\n "}},
		{"both inputs", "同時", 0, []string{"add", "--text", "A", "--text-file", badFile}},
		{"explicit empty input", "同時", 0, []string{"add", "--text=", "--text-file", badFile}},
		{"missing file", "読み込み", 0, []string{"add", "--text-file", filepath.Join(dir, "missing")}},
		{"file encoding", "UTF-8", 0, []string{"add", "--text-file", badFile}},
		{"non-leap day", "日付", 0, []string{"add", "--text", "A", "-d", "2026-02-29"}},
		{"date format", "日付", 0, []string{"rename", "--name", "A", "--date", "2026/01/01"}},
		{"empty date", "日付", 0, []string{"delete", "-t", id, "--date="}},
		{"add invalid post number", "記事番号", 0, []string{"add", "--post-number=0", "--text", "追加"}},
		{"upsert invalid revision", "リビジョン", 0, []string{"upsert", "-p729", "--expected-revision=0", "--match-line", "定期", "--text", "定期"}},
		{"edit invalid post number", "記事番号", 0, []string{"edit", "--post-number=0", "-t", id, "--text", "修正"}},
		{"delete invalid revision", "リビジョン", 0, []string{"delete", "-p729", "-t", id, "--expected-revision=0"}},
		{"short ID", "タイムスタンプ", 0, []string{"edit", "-t", "1530", "--text", "A"}},
		{"invalid digit", "タイムスタンプ", 0, []string{"delete", "-t", "1200010xxx00"}},
		{"invalid hour", "タイムスタンプ", 0, []string{"add", "--text", "A", "-t", "240000000000"}},
		{"invalid minute", "タイムスタンプ", 0, []string{"delete", "-t", "156000000000"}},
		{"invalid second", "タイムスタンプ", 0, []string{"delete", "-t", "123460000000"}},
		{"empty ID", "タイムスタンプ", 0, []string{"add", "--text", "A", "--timestamp="}},
		{"empty short ID", "タイムスタンプ", 0, []string{"add", "--text", "A", "-t="}},
		{"empty prefix", "category_prefix", 0, []string{"add", "--text", "A", "-c", ""}},
		{"invalid override", "category_prefix", 0, []string{"delete", "-t", id, "--category-prefix", "../foo"}},
		{"trim before validation", "バリデーション", 1, []string{"edit", "-t", id, "--text", " 9:05 実施"}},
		{"text issues", "バリデーション", 2, []string{"add", "--text", "**太字**\n---"}},
		{"title issues", "バリデーション", 3, []string{"rename", "--name", "#朝 昼!"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupNoRequests(t)
			checkJSONError(t, tc.want, tc.issues, tc.args...)
		})
	}
}

func TestCLIEnvironment(t *testing.T) {
	for _, key := range []string{"ESA_TEAM_NAME", "ESA_SCRATCHPAD_ACCESS_TOKEN", "ESA_CATEGORY_PREFIX"} {
		t.Run(key, func(t *testing.T) {
			setupNoRequests(t)
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
			checkJSONError(t, key, 0, "add", "--text", "A", "-c", "別カテゴリ")
		})
	}
	t.Run("invalid prefix even with override", func(t *testing.T) {
		setupNoRequests(t)
		t.Setenv("ESA_CATEGORY_PREFIX", "日報//メモ")
		checkJSONError(t, "category_prefix", 0, "add", "--text", "A", "-c", "別カテゴリ")
	})
}

func TestCLIPlainErrors(t *testing.T) {
	setupNoRequests(t)
	_, stderr := invoke(t, 1, "add")
	if !strings.HasPrefix(stderr, "Error:") || !strings.Contains(stderr, "--text") {
		t.Errorf("missing text error: %q", stderr)
	}
	_, stderr = invoke(t, 1, "add", "--text", "**メモ**\n---")
	if strings.Count(stderr, "Validation: ") != 2 {
		t.Errorf("want two separate issues on stderr, got %q", stderr)
	}
}

func TestWriteJSONFailure(t *testing.T) {
	r, w := io.Pipe()
	r.Close()
	defer w.Close()
	var stderr strings.Builder
	code := writeJSON(w, &stderr, map[string]any{"success": true})
	if code != 1 || !strings.Contains(stderr.String(), io.ErrClosedPipe.Error()) {
		t.Fatalf("exit=%d, stderr=%q", code, stderr.String())
	}
}
