package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/syou6162/esa-go/esa"
	"github.com/syou6162/esa-go/scratchpad"
)

type result struct {
	post      *esa.Post
	timestamp scratchpad.TimestampID
	message   string
}

type command struct {
	action    string
	date      time.Time
	timestamp scratchpad.TimestampID
	text      string
	name      string
	images    []string
}

func (o options) execute(ctx context.Context, now time.Time, stderr io.Writer) (result, error) {
	cfg, err := loadConfig(stderr)
	if err != nil {
		return result{}, err
	}
	if o.flags.Changed("category-prefix") {
		if err := validatePrefix(o.prefix); err != nil {
			return result{}, err
		}
		cfg.prefix = o.prefix
	}

	cmd := command{action: o.action, date: now, name: o.name}
	switch o.action {
	case "add", "edit":
		cmd.text, err = o.readText()
	case "rename":
		err = validateTitle(o.name)
	}
	if err != nil {
		return result{}, err
	}

	if o.flags.Changed("timestamp") {
		cmd.timestamp, err = scratchpad.ParseTimestampID(o.timestamp)
		if err != nil {
			return result{}, fmt.Errorf("タイムスタンプIDが不正です: %w", err)
		}
	} else if o.action == "add" {
		cmd.timestamp = scratchpad.NewTimestampIDFromTime(now)
	}
	if o.flags.Changed("date") {
		cmd.date, err = time.ParseInLocation(time.DateOnly, o.date, now.Location())
		if err != nil {
			return result{}, fmt.Errorf("日付の形式が不正です (YYYY-MM-DD): %w", err)
		}
	}
	// 本文中のアンカーが次のメモと区別できない場合は、保存後に読めなくなる。
	if cmd.text != "" {
		entry := scratchpad.Entry{TimestampID: cmd.timestamp, Text: cmd.text}
		if _, err := scratchpad.ParseEntries(entry.Body()); err != nil {
			return result{}, scratchpad.NewValidationError([]string{"本文中に別のメモの先頭と区別できないアンカーがあります"})
		}
	}
	if len(o.images) > 0 {
		dir, err := os.MkdirTemp("", "esa-scratchpad-*")
		if err != nil {
			return result{}, err
		}
		defer os.RemoveAll(dir)
		for i, path := range o.images {
			staged, err := stageImage(dir, i, path)
			if err != nil {
				return result{}, fmt.Errorf("画像%d (%q): %w", i+1, path, err)
			}
			cmd.images = append(cmd.images, staged)
		}
	}
	return cmd.apply(ctx, cfg)
}

func findDailyPost(ctx context.Context, client *esa.Client, category string) (*esa.Post, error) {
	// category: は部分一致のため、更新の新しい子カテゴリが日別記事を隠してしまう。
	found, err := client.SearchPosts(ctx, esa.SearchPostsInput{
		Query: fmt.Sprintf("on:%q", category), PerPage: 1,
	})
	if err != nil {
		return nil, apiError("検索", err)
	}
	// 改名済みのラクガキ帳もあるため、タイトルや更新順では対象を特定できない。
	if found.TotalCount > 1 {
		return nil, fmt.Errorf("対象カテゴリに複数の記事があります。記事を変更しません: %s", category)
	}
	if len(found.Posts) == 0 {
		return nil, nil
	}
	post := &found.Posts[0]
	if post.Category != category {
		return nil, fmt.Errorf("検索結果のカテゴリが対象と一致しません: %q (対象: %q)", post.Category, category)
	}
	return post, nil
}

func (cmd command) apply(ctx context.Context, cfg config) (result, error) {
	category := cfg.prefix + "/" + cmd.date.Format("2006/01/02")
	post, err := findDailyPost(ctx, cfg.client, category)
	if err != nil {
		return result{}, err
	}
	if post == nil && cmd.action != "add" {
		return result{}, fmt.Errorf("指定日付の投稿が見つかりません: %s", category)
	}
	if post == nil && cfg.postName == "" {
		return result{}, errors.New("新規作成時にESA_POST_NAMEは空にできません")
	}
	if cmd.action == "rename" {
		renamed, err := cfg.client.UpdatePostName(ctx, esa.UpdatePostNameInput{
			PostNumber: post.Number, Name: cmd.name, Message: "タイトル変更",
		})
		if err != nil {
			return result{}, apiError("更新", err)
		}
		return result{post: renamed, message: "タイトルを変更しました"}, nil
	}

	var entries scratchpad.Entries
	if post != nil {
		entries, err = scratchpad.ParseEntries(post.BodyMD)
		if err != nil {
			return result{}, fmt.Errorf("本文パースエラー (IDの重複や区切りを確認してください): %w", err)
		}
	}
	entry, err := cmd.targetEntry(entries)
	if err != nil {
		return result{}, err
	}
	if len(cmd.images) > 0 {
		entry.Text, err = appendImages(ctx, cfg.client, entry.Text, cmd.images)
		if err != nil {
			return result{}, err
		}
		if err := checkAfterUpload(ctx, cfg.client, category, post); err != nil {
			return result{}, err
		}
	}
	if post == nil {
		created, err := cfg.client.CreatePost(ctx, esa.CreatePostInput{
			Name: cfg.postName, Category: category, BodyMD: scratchpad.Entries{entry}.Body(),
			Tags: withWeekday(nil, cmd.date), Message: "新規作成",
		})
		if err != nil {
			return result{}, apiError("作成", err)
		}
		return result{post: created, timestamp: entry.TimestampID, message: "エントリを投稿しました"}, nil
	}
	var message, success string
	switch cmd.action {
	case "add":
		entries = append(entries, entry)
		message, success = "エントリ追加", "エントリを投稿しました"
	case "edit":
		entries = entries.Update(entry)
		message, success = "エントリ修正", "エントリを修正しました"
	case "delete":
		entries = entries.Delete(entry.TimestampID)
		message, success = "エントリ削除", "エントリを削除しました"
	}
	updated, err := cfg.client.UpdatePost(ctx, esa.UpdatePostInput{
		PostNumber: post.Number, BodyMD: entries.Body(),
		Tags: withWeekday(post.Tags, cmd.date), Message: message,
	})
	if err != nil {
		return result{}, apiError("更新", err)
	}
	return result{post: updated, timestamp: entry.TimestampID, message: success}, nil
}

// 存在しないIDや重複するIDに対して画像を送信しないよう、先に操作対象を決める。
func (cmd command) targetEntry(entries scratchpad.Entries) (scratchpad.Entry, error) {
	ts := cmd.timestamp
	switch cmd.action {
	case "add":
		id, err := entries.MakeUniqueTimestamp(ts)
		if err != nil {
			return scratchpad.Entry{}, fmt.Errorf("タイムスタンプIDの採番エラー: %w", err)
		}
		return scratchpad.Entry{TimestampID: id, Text: cmd.text}, nil
	case "edit", "delete":
		// 同一IDの重複はParseEntriesがエラーにする。
		entry, found := entries.Find(ts)
		if !found {
			return scratchpad.Entry{}, fmt.Errorf("エントリが見つかりません: %w", &scratchpad.EntryNotFoundError{TimestampID: ts})
		}
		// editで画像だけ指定された場合は、今の本文と画像を残して追記する。
		if cmd.action == "edit" && cmd.text != "" {
			entry = entry.WithText(cmd.text)
		}
		return entry, nil
	default:
		return scratchpad.Entry{}, fmt.Errorf("不明なコマンド: %s", cmd.action)
	}
}

// アップロード中に別の操作があれば、古い本文で上書きせずに終了する。
func checkAfterUpload(ctx context.Context, client *esa.Client, category string, before *esa.Post) error {
	if before == nil {
		current, err := findDailyPost(ctx, client, category)
		if err != nil {
			return err
		}
		if current != nil {
			return errors.New("画像のアップロード中に記事が作成されたため投稿を中止しました")
		}
		return nil
	}
	current, err := client.GetPost(ctx, before.Number)
	if err != nil {
		return apiError("再取得", err)
	}
	if current.Category != category || current.RevisionNumber != before.RevisionNumber ||
		current.BodyMD != before.BodyMD || !slices.Equal(current.Tags, before.Tags) {
		return errors.New("画像のアップロード中に記事が変更されたため更新を中止しました")
	}
	return nil
}

func withWeekday(tags []string, date time.Time) []string {
	weekdays := []string{"日曜日", "月曜日", "火曜日", "水曜日", "木曜日", "金曜日", "土曜日"}
	for _, tag := range tags {
		if slices.Contains(weekdays, tag) {
			return tags
		}
	}
	return append(tags, weekdays[date.Weekday()])
}
