package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestChangeReasonInRevisionMessage(t *testing.T) {
	api := setupImageCLI(t)
	const next = "153000123457"
	first := entryBlock(entryID, "メモ")
	second := entryBlock(next, "追加")
	edited := entryBlock(next, "追加\n\n![画像1](https://images.esa.io/uploads/a.png)")
	for _, step := range []struct {
		args                           []string
		operation, reason, body, title string
	}{
		{[]string{"add", "-t", entryID, "--text", "メモ"}, "新規作成", "  忘れないため  ", first, "ラクガキ帳"},
		{[]string{"add", "-t", next, "--text", "追加"}, "エントリ追加", "\t　 ", second + "\n\n" + first, "ラクガキ帳"},
		{[]string{"edit", "-t", next, "--image", filepath.Join(api.dir, "a.png")}, "エントリ修正", "写真が届いたため", edited + "\n\n" + first, "ラクガキ帳"},
		{[]string{"rename", "--name", "観戦記"}, "タイトル変更", "検索用: 🏓\n試合名を反映", edited + "\n\n" + first, "観戦記"},
		{[]string{"delete", "-t", next}, "エントリ削除", "重複解消", first, "観戦記"},
	} {
		out, stderr := invoke(t, 0, append(step.args, "-d", day, "--change-reason", step.reason, "--json")...)
		if api.lastWrite["message"] != step.operation+": "+step.reason ||
			api.post["body_md"] != step.body || api.post["name"] != step.title {
			t.Fatalf("%s: write=%#v post=%#v", step.operation, api.lastWrite, api.post)
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(out), &data); err != nil || stderr != "" || data["success"] != true ||
			data["message"] != nil || data["change_reason"] != nil {
			t.Fatalf("%s: stdout=%q stderr=%q", step.operation, out, stderr)
		}
	}
}

func TestChangeReasonErrors(t *testing.T) {
	setupNoRequests(t)
	for _, args := range [][]string{
		{"add", "--image", "missing.png"},
		{"edit", "-t", entryID, "--text", "修正"},
		{"delete", "-t", entryID},
		{"rename", "--name", "観戦記"},
	} {
		checkJSONError(t, "変更理由", 0, append(args, "--change-reason=")...)
	}
	for _, args := range [][]string{
		{"add", "--text", "メモ", "--change-reason", "--json"},
		{"edit", "-t", entryID, "--text", "修正", "--change-reason=A", "--change-reason=B"},
		{"list", "--change-reason=A"},
		{"get", "-t", entryID, "--change-reason=A"},
		{"list-tags", "--change-reason=A"},
		{"list-allowed-tags", "--change-reason=A"},
		{"add-tag", "--tag", "卓球", "--change-reason=A"},
		{"remove-tag", "--tag", "卓球", "--change-reason=A"},
		{"list-revisions", "--change-reason=A"},
		{"get-revision", "--revision-number", "1", "--change-reason=A"},
	} {
		invoke(t, 2, args...)
	}
}
