package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/syou6162/esa-go/esa"
)

func parsePositiveInt(raw, label string) (int, error) {
	n, err := strconv.ParseUint(raw, 10, strconv.IntSize-1)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("%sは正の整数で指定してください", label)
	}
	return int(n), nil
}

func (cmd command) readPost(ctx context.Context, cfg config) (*esa.Post, error) {
	if cmd.postNumber != 0 {
		post, err := cfg.client.GetPost(ctx, cmd.postNumber)
		if err != nil {
			return nil, apiError("取得", err)
		}
		// 記事番号が分かっていても、別カテゴリの本文は表示しない。
		day, ok := strings.CutPrefix(post.Category, cfg.prefix+"/")
		if _, err := time.Parse(dayPathLayout, day); !ok || err != nil {
			return nil, fmt.Errorf("記事 #%d は対象のラクガキ帳のカテゴリにありません", post.Number)
		}
		return post, nil
	}

	dir, err := stateDirPath()
	if err != nil {
		return nil, err
	}
	index, err := readPostIndex(dir)
	if err != nil {
		return nil, err
	}
	category := cmd.category(cfg.prefix)
	post, err := index.lookup(ctx, cfg.client, category)
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, fmt.Errorf("指定日付の投稿が見つかりません: %s", category)
	}
	return post, nil
}

func (cmd command) read(ctx context.Context, cfg config) (result, error) {
	post, err := cmd.readPost(ctx, cfg)
	if err != nil {
		return result{}, err
	}
	if cmd.action == "get-post" || cmd.action == "list-tags" {
		return result{post: post}, nil
	}
	entries, err := parseEntries(post)
	if err != nil {
		return result{}, err
	}
	if cmd.action == "list" {
		items := make([]entrySummary, 0, len(entries))
		for _, entry := range entries.Sorted() {
			items = append(items, entrySummary{
				TimestampID: entry.ID(), DisplayTime: entry.DisplayTime(),
				FirstLine: entry.FirstLine(), EntryURL: entryURL(post.URL, entry.TimestampID),
			})
		}
		return result{post: post, entries: items}, nil
	}
	entry, err := cmd.targetEntry(entries)
	if err != nil {
		return result{}, err
	}
	return result{post: post, timestamp: entry.TimestampID, text: entry.Text}, nil
}
