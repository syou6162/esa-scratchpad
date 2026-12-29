package main

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	return cmd.apply(ctx, cfg)
}

func (cmd command) apply(ctx context.Context, cfg config) (result, error) {
	category := cfg.prefix + "/" + cmd.date.Format("2006/01/02")
	// category: は部分一致のため、更新の新しい子カテゴリが日別記事を隠してしまう。
	found, err := cfg.client.SearchPosts(ctx, esa.SearchPostsInput{
		Query: fmt.Sprintf("on:%q", category), PerPage: 1,
	})
	if err != nil {
		return result{}, apiError("検索", err)
	}
	// 改名済みのラクガキ帳もあるため、タイトルや更新順では対象を特定できない。
	if found.TotalCount > 1 {
		return result{}, fmt.Errorf("対象カテゴリに複数の記事があります。記事を変更しません: %s", category)
	}
	if found.Posts == nil || len(found.Posts) != found.TotalCount {
		return result{}, errors.New("検索結果が不正です。記事を変更しません")
	}
	if len(found.Posts) == 0 {
		if cmd.action != "add" {
			return result{}, fmt.Errorf("指定日付の投稿が見つかりません: %s", category)
		}
		entries := scratchpad.Entries{{TimestampID: cmd.timestamp, Text: cmd.text}}
		created, err := cfg.client.CreatePost(ctx, esa.CreatePostInput{
			Name: cfg.postName, Category: category, BodyMD: entries.Body(),
			Tags: withWeekday(nil, cmd.date), Message: "新規作成",
		})
		if err != nil {
			return result{}, apiError("作成", err)
		}
		return result{post: created, timestamp: cmd.timestamp, message: "エントリを投稿しました"}, nil
	}
	post := &found.Posts[0]
	if post.Category != category {
		return result{}, fmt.Errorf("検索結果のカテゴリが対象と一致しません: %q (対象: %q)", post.Category, category)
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
	return cmd.updateEntries(ctx, cfg.client, post)
}

func (cmd command) updateEntries(ctx context.Context, client *esa.Client, post *esa.Post) (result, error) {
	entries, err := scratchpad.ParseEntries(post.BodyMD)
	if err != nil {
		return result{}, fmt.Errorf("本文パースエラー: %w", err)
	}
	var message, success string
	ts := cmd.timestamp
	switch cmd.action {
	case "add":
		ts, err = entries.MakeUniqueTimestamp(ts)
		if err != nil {
			return result{}, fmt.Errorf("タイムスタンプIDの採番エラー: %w", err)
		}
		entries = append(entries, scratchpad.Entry{TimestampID: ts, Text: cmd.text})
		message, success = "エントリ追加", "エントリを投稿しました"
	case "edit", "delete":
		index := slices.IndexFunc(entries, func(e scratchpad.Entry) bool { return e.IsSameTimestampID(ts) })
		if index < 0 {
			return result{}, fmt.Errorf("エントリが見つかりません: %w", &scratchpad.EntryNotFoundError{TimestampID: ts})
		}
		if _, duplicate := entries[index+1:].Find(ts); duplicate {
			return result{}, fmt.Errorf("タイムスタンプIDが重複しています: %s", ts)
		}
		if cmd.action == "edit" {
			entries = entries.Update(entries[index].WithText(cmd.text))
			message, success = "エントリ修正", "エントリを修正しました"
		} else {
			entries = entries.Delete(ts)
			message, success = "エントリ削除", "エントリを削除しました"
		}
	default:
		return result{}, fmt.Errorf("不明なコマンド: %s", cmd.action)
	}
	updated, err := client.UpdatePost(ctx, esa.UpdatePostInput{
		PostNumber: post.Number, BodyMD: entries.Body(),
		Tags: withWeekday(post.Tags, cmd.date), Message: message,
	})
	if err != nil {
		return result{}, apiError("更新", err)
	}
	return result{post: updated, timestamp: ts, message: success}, nil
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
