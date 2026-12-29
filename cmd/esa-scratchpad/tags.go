package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/syou6162/esa-go/esa"
)

const allowedTagsKey = "ESA_SCRATCHPAD_ALLOWED_TAGS"

type allowedTag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// encoding/json の構造体へのデコードは重複キーや大文字小文字の違いで
// name を上書きする。許可する名前を取り違えないよう、各キーは完全一致で1回だけ読む。
func (item *allowedTag) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	start, err := dec.Token()
	if err != nil || start != json.Delim('{') {
		return errors.New("許可タグはオブジェクトで指定してください")
	}
	fields := map[json.Token]*string{"name": &item.Name, "description": &item.Description}
	for dec.More() {
		key, err := dec.Token()
		dst, known := fields[key]
		if err != nil || !known {
			return errors.New("許可タグに未知または重複したキーがあります")
		}
		value, err := dec.Token()
		text, ok := value.(string)
		if err != nil || !ok {
			return errors.New("タグ名と説明は文字列で指定してください")
		}
		*dst = text
		delete(fields, key)
	}
	return nil
}

func parseTag(name string) (esa.Tag, error) {
	tag, err := esa.ParseTag(name)
	if err != nil {
		return esa.Tag{}, err
	}
	if strings.ContainsFunc(name, isTerminalControl) {
		return esa.Tag{}, errors.New("タグ名に制御文字は使用できません")
	}
	if slices.Contains(weekdays, name) {
		return esa.Tag{}, errors.New("曜日タグは自動付与されるため変更できません")
	}
	return tag, nil
}

// 許可リストは変更操作と list-allowed-tags だけで読む。
// 設定がなくても既存のコマンドや記事のタグ一覧は利用できる。
func loadAllowedTags() ([]allowedTag, error) {
	raw, ok := os.LookupEnv(allowedTagsKey)
	if !ok {
		return []allowedTag{}, nil
	}
	return parseAllowedTags(raw)
}

// encoding/json は単独のサロゲートを U+FFFD に置き換える。許可タグが別の
// 名前に変わらないよう、デコード前に JSON の Unicode エスケープを確認する。
func validTagEncoding(raw string) bool {
	if !utf8.ValidString(raw) {
		return false
	}
	for {
		_, escape, found := strings.Cut(raw, `\`)
		if !found {
			return true
		}
		if escape == "" {
			return false
		}
		if escape[0] != 'u' {
			// \\ は文字としてのバックスラッシュ。直後の u は通常の文字。
			raw = escape[1:]
			continue
		}
		if len(escape) < 5 {
			return false
		}
		first, err := strconv.ParseUint(escape[1:5], 16, 16)
		if err != nil {
			return false
		}
		raw = escape[5:]
		if !utf16.IsSurrogate(rune(first)) {
			continue
		}
		if len(raw) < 6 || !strings.HasPrefix(raw, `\u`) {
			return false
		}
		second, err := strconv.ParseUint(raw[2:6], 16, 16)
		if err != nil || utf16.DecodeRune(rune(first), rune(second)) == utf8.RuneError {
			return false
		}
		raw = raw[6:]
	}
}

func parseAllowedTags(raw string) ([]allowedTag, error) {
	if !validTagEncoding(raw) {
		return nil, fmt.Errorf("%s に正しいUTF-8のJSONを指定してください", allowedTagsKey)
	}
	var tags []allowedTag
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return nil, fmt.Errorf("%s: %w", allowedTagsKey, err)
	}
	if tags == nil {
		return nil, fmt.Errorf("%s は name と任意の description を持つJSON配列で指定してください", allowedTagsKey)
	}
	seen := make(map[string]bool, len(tags))
	for i, item := range tags {
		if _, err := parseTag(item.Name); err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", allowedTagsKey, i, err)
		}
		if seen[item.Name] {
			return nil, fmt.Errorf("%s[%d]: タグ名が重複しています", allowedTagsKey, i)
		}
		seen[item.Name] = true
		if strings.TrimSpace(item.Description) != item.Description || strings.ContainsFunc(item.Description, isTerminalControl) {
			return nil, fmt.Errorf("%s[%d]: description の前後の空白や制御文字は使用できません", allowedTagsKey, i)
		}
	}
	return tags, nil
}

func permittedTag(name string) (esa.Tag, error) {
	tag, err := parseTag(name)
	if err != nil {
		return esa.Tag{}, err
	}
	allowed, err := loadAllowedTags()
	if err != nil {
		return esa.Tag{}, err
	}
	for _, item := range allowed {
		if item.Name == name {
			return tag, nil
		}
	}
	return esa.Tag{}, fmt.Errorf("許可されていないタグです。list-allowed-tags で %s を確認してください", allowedTagsKey)
}

// 既存の書き込みと同じロックを取ってから記事を取得し、最新のタグだけを更新する。
func (cmd command) updateTag(ctx context.Context, cfg config, warn io.Writer) (result, error) {
	post, err := cmd.readPost(ctx, cfg)
	if err != nil {
		return result{}, err
	}
	name := cmd.tag.String()
	tags := slices.Clone(post.Tags)
	present := slices.Contains(tags, name)
	var operation string
	switch cmd.action {
	case "add-tag":
		if present {
			return result{post: post, message: "タグは既に付いています"}, nil
		}
		tags = append(tags, name)
		operation = "追加"
	case "remove-tag":
		if !present {
			return result{}, fmt.Errorf("記事 #%d に指定したタグが見つかりません", post.Number)
		}
		tags = slices.DeleteFunc(tags, func(tag string) bool { return tag == name })
		operation = "削除"
	}
	updated, err := cfg.client.UpdateTags(ctx, esa.UpdateTagsInput{
		PostNumber: post.Number, Tags: tags, Message: "タグ更新: " + name + "を" + operation,
	})
	if err != nil {
		return result{}, apiError("タグ更新", err)
	}
	if updated.Number != post.Number {
		return result{}, errors.New("タグ更新応答の記事番号が対象と異なります。再実行前に記事を確認してください")
	}
	// esaのタグ更新は配列全体の置換。ロック外の更新が疑われても、
	// 保存後に自動で再送するとさらに別の変更を消す可能性がある。
	if post.RevisionNumber > 0 && updated.RevisionNumber-post.RevisionNumber > 1 {
		fmt.Fprintf(warn, "Warning: 記事 #%d のタグは更新済みですが、リビジョンが %d から %d に進みました。別のタグ変更を上書きした可能性があります。再送せず編集履歴を確認してください。\n", post.Number, post.RevisionNumber, updated.RevisionNumber)
	}
	return result{post: updated, changed: true, message: "タグを" + operation + "しました"}, nil
}
