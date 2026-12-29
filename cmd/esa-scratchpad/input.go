package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/syou6162/esa-go/scratchpad"
	"github.com/syou6162/esa-go/textstyle"
)

func validatePrefix(prefix string) error {
	p := strings.TrimSpace(prefix)
	switch {
	case p == "":
		return errors.New("Invalid configuration value: category_prefixは空にできません")
	case strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/"):
		return errors.New("Invalid configuration value: category_prefixの先頭/末尾に/は使えません")
	case strings.Contains(p, ".."):
		return errors.New("Invalid configuration value: category_prefixに..は使えません")
	case strings.Contains(p, "//"):
		return errors.New("Invalid configuration value: category_prefixに連続する//は使えません")
	}
	return nil
}

func (o options) readText() (string, error) {
	hasText, hasFile := o.flags.Changed("text"), o.flags.Changed("text-file")
	text := o.text
	switch {
	case hasText && hasFile:
		return "", errors.New("--text と --text-file は同時に指定できません")
	case hasFile:
		data, err := os.ReadFile(o.textFile)
		if err != nil {
			return "", fmt.Errorf("ファイル読み込みに失敗しました: %w", err)
		}
		if !utf8.Valid(data) {
			return "", fmt.Errorf("ファイル読み込みに失敗しました: %s: UTF-8ではありません", o.textFile)
		}
		text = string(data)
	case !hasText && len(o.attachments) > 0:
		return "", nil
	case !hasText:
		return "", errors.New("テキストが指定されていません。--text または --text-file を使用してください")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("テキストが空です")
	}
	if o.action == "upsert" {
		// esa-go の ParseEntries と同じ改行に揃え、再実行時の本文比較にも使う。
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
		if err := validateMatchLine(text, o.matchLine); err != nil {
			return "", err
		}
	}
	return text, validateText(text)
}

var (
	leadingTime = regexp.MustCompile(`^(?:[01]?\p{Nd}|2[0-3]):[0-5]\p{Nd}`)
	listMarker  = regexp.MustCompile(`^[-*][\s\p{Z}\x0b\x{85}]`)
	heading     = regexp.MustCompile(`(?m)^#{1,6}[\s\p{Z}\x0b\x{85}]`)
	titleStart  = regexp.MustCompile(`^[a-zA-Z0-9\x{3040}-\x{30ff}\x{4e00}-\x{9fff}\x{ff65}-\x{ff9f}]`)
)

// 行頭の中黒を許可するため、esa-goの記法ルールを個別に適用する。
func validateText(text string) error {
	var issues []string
	// ParseEntriesは改行の直後にある --- をエントリの境界として扱う。
	// 表の区切り行にも先頭の | が必要な場合は、書き込む前に知らせる。
	for line := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == '\r' || r == '\n' }) {
		if strings.Contains(line, "---") && !strings.Contains(line, "|") {
			issues = append(issues, "区切り線(---)が含まれています")
			break
		}
		if strings.HasPrefix(line, "---") {
			issues = append(issues, "表の区切り行が --- で始まっています。行頭に | を付けてください")
			break
		}
	}
	issues = append(issues, textstyle.ValidateBold(text)...)
	if heading.MatchString(text) {
		issues = append(issues, "Markdown見出し(#)が使用されています")
	}
	issues = append(issues, textstyle.ValidateFullWidthColon(text)...)
	issues = append(issues, textstyle.ValidateFullWidthParentheses(text)...)
	if leadingTime.MatchString(text) {
		issues = append(issues, "冒頭に時刻が含まれています。時刻はシステムが自動挿入するため不要です")
	}
	if listMarker.MatchString(text) {
		issues = append(issues, "冒頭にマークダウンリスト記法(- / *)が使用されています。タイムスタンプ挿入でスタイルが崩れるため使用できません")
	}
	if len(issues) > 0 {
		return scratchpad.NewValidationError(issues)
	}
	return nil
}

// 記事名には半角空白を許さず、先頭に使える文字を制限する。
func validateTitle(title string) error {
	var issues []string
	if title == "" {
		return scratchpad.NewValidationError([]string{"タイトルが空です"})
	}
	if strings.Contains(title, "/") {
		issues = append(issues, "スラッシュ(/)はカテゴリ区切りとして解釈されるため使用できません")
	}
	if strings.ContainsAny(title, " \u3000") {
		issues = append(issues, "スペース（半角・全角）は使用できません")
	}
	if !titleStart.MatchString(title) {
		issues = append(issues, "先頭に記号は使用できません")
	}
	if strings.ContainsAny(title, ".。") {
		issues = append(issues, "ピリオド(.・。)は使用できません。区切りには読点(、)を使ってください")
	}
	if strings.ContainsAny(title, "!?！？") {
		issues = append(issues, "感嘆符・疑問符(!?！？)は使用できません")
	}
	if strings.ContainsAny(title, "\n\r") {
		issues = append(issues, "改行文字は使用できません")
	}
	if len(issues) > 0 {
		return scratchpad.NewValidationError(issues)
	}
	return nil
}
