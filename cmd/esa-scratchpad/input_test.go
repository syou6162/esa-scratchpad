package main

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/syou6162/esa-go/scratchpad"
)

func TestValidatePrefix(t *testing.T) {
	for _, tc := range []struct{ name, prefix, issue string }{
		{"nested with spaces", "Team Notes/日報", ""},
		{"single period", "example.com/ラクガキ帳", ""},
		{"empty", "", "空"},
		{"whitespace", " \t\u3000", "空"},
		{"leading slash", " /日報", "先頭"},
		{"trailing slash", "日報/ ", "末尾"},
		{"double dot", "日報/../メモ", ".."},
		{"double slash", "日報//メモ", "//"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validatePrefix(tc.prefix)
			if tc.issue == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.issue) {
				t.Fatalf("validatePrefix(%q) = %v, want error containing %q", tc.prefix, err, tc.issue)
			}
		})
	}
}

type validationCase struct {
	name, input string
	issues      []string
}

func checkValidation(t *testing.T, validate func(string) error, cases []validationCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validate(tc.input)
			if len(tc.issues) == 0 {
				if err != nil {
					t.Fatalf("unexpected rejection of %q: %v", tc.input, err)
				}
				return
			}
			ve, ok := errors.AsType[*scratchpad.ValidationError](err)
			if !ok || len(ve.Issues) != len(tc.issues) {
				t.Fatalf("validate(%q) = %v, want issues %q", tc.input, err, tc.issues)
			}
			for _, issue := range tc.issues {
				if !slices.ContainsFunc(ve.Issues, func(s string) bool { return strings.Contains(s, issue) }) {
					t.Errorf("missing %q in %q", issue, ve.Issues)
				}
			}
		})
	}
}

func TestValidateText(t *testing.T) {
	checkValidation(t, validateText, []validationCase{
		{"plain", "会議は15:30から (予定)", nil},
		{"middle dot", "・朝\n・昼", nil},
		{"later time and list", "予定\n9:05 朝\n- 昼\n* 夜", nil},
		{"not a heading", "#hashtag\n####### 本文", nil},
		{"table", "| A | B |\n|---|---|\n| 1 | 2 |", nil},
		{"separator", "本文\n---\n続き", []string{"区切り線"}},
		{"ambiguous table", "A|B\n---|---\n1|2", []string{"表の区切り行"}},
		{"ambiguous table CR", "A|B\r---|---", []string{"表の区切り行"}},
		{"bold", "これは**太字**", []string{"ボールド"}},
		{"heading", "# 見出し", []string{"見出し"}},
		{"later heading", "本文\n######\u3000見出し", []string{"見出し"}},
		{"colon", "項目：値", []string{"全角コロン"}},
		{"opening parenthesis", "補足（", []string{"全角括弧"}},
		{"closing parenthesis", "補足）", []string{"全角括弧"}},
		{"short hour", "9:05 朝", []string{"時刻"}},
		{"last minute", "23:59 深夜", []string{"時刻"}},
		{"unicode digits", "1５:3０ 昼", []string{"時刻"}},
		{"hour outside clock", "24:00", nil},
		{"minute outside clock", "23:60", nil},
		{"hyphen list", "- 項目", []string{"リスト"}},
		{"star list", "*\u3000項目", []string{"リスト"}},
		{"multiple", "# 見出し\n---\n**太字**（括弧）：", []string{"区切り線", "ボールド", "見出し", "全角括弧", "全角コロン"}},
	})
}

func TestValidateTitle(t *testing.T) {
	checkValidation(t, validateTitle, []validationCase{
		{"kanji", "今日のラクガキ", nil},
		{"hiragana", "きょう", nil},
		{"katakana", "カタカナ#メモ", nil},
		{"halfwidth kana", "ｶﾀｶﾅ", nil},
		{"ASCII letter", "Notes", nil},
		{"digit", "2026年", nil},
		{"empty", "", []string{"空"}},
		{"slash", "日報/メモ", []string{"スラッシュ"}},
		{"space", "a b", []string{"スペース"}},
		{"ideographic space", "a\u3000b", []string{"スペース"}},
		{"leading symbol", "#タイトル", []string{"先頭"}},
		{"fullwidth letter", "Ｂ型", []string{"先頭"}},
		{"fullwidth digit", "３日目", []string{"先頭"}},
		{"period", "朝.昼", []string{"ピリオド"}},
		{"full stop", "朝。昼", []string{"ピリオド"}},
		{"exclamation", "朝!", []string{"感嘆符"}},
		{"question", "朝?", []string{"疑問符"}},
		{"fullwidth exclamation", "朝！", []string{"感嘆符"}},
		{"fullwidth question", "朝？", []string{"疑問符"}},
		{"LF", "朝\n昼", []string{"改行"}},
		{"CR", "朝\r昼", []string{"改行"}},
		{"multiple", "#タイトル/パス 区切り.終?\n", []string{"先頭", "スラッシュ", "スペース", "ピリオド", "疑問符", "改行"}},
	})
}
