package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/syou6162/esa-go/esa"
)

// 1回のCLI実行でロックを保持している間だけ使う。
type dailyPosts struct {
	client *esa.Client
	dir    string
	index  postIndex
	warn   io.Writer
}

// 書き込みロックの取得後、画像送信や変更不要の判定よりも前に対象と版を確認する。
func (cmd command) lookupForWrite(ctx context.Context, cfg config, posts *dailyPosts) (*esa.Post, error) {
	// 番号指定とタグ操作は記事番号の記録や新規作成を行わない。
	if cmd.postNumber != 0 || cmd.action == "add-tag" || cmd.action == "remove-tag" {
		post, err := cmd.readPost(ctx, cfg)
		if err != nil {
			return nil, err
		}
		if cmd.expectedRevision != 0 && post.RevisionNumber != cmd.expectedRevision {
			return nil, fmt.Errorf("記事 #%d の最新版 (%d) が確認済みのリビジョン %d と一致しません。get-post で内容を確認し直してください", post.Number, post.RevisionNumber, cmd.expectedRevision)
		}
		return post, nil
	}

	index, err := readPostIndex(posts.dir)
	if err != nil {
		return nil, err
	}
	posts.index = index
	category := cmd.category(cfg.prefix)
	post, err := posts.lookup(ctx, category)
	if err != nil || post != nil {
		return post, err
	}
	if cmd.action != "add" && cmd.action != "upsert" {
		return nil, fmt.Errorf("指定日付の投稿が見つかりません: %s", category)
	}
	if cfg.postName == "" {
		return nil, errors.New("新規作成時にESA_POST_NAMEは空にできません")
	}
	return nil, nil
}

func (d dailyPosts) lookup(ctx context.Context, category string) (*esa.Post, error) {
	post, err := d.index.lookup(ctx, d.client, category)
	if err != nil || post == nil {
		return nil, err
	}
	team := d.client.TeamName()
	if d.index[team][category].Number != post.Number {
		if err := d.index.save(d.dir, team, category, postRef{Number: post.Number}); err != nil {
			return nil, err
		}
	}
	return post, nil
}

// 検索は記事番号の特定にだけ使い、本文・タグは必ず番号で直接取得する。
// list/get も使うため、ここでは取得した番号を保存しない。
func (index postIndex) lookup(ctx context.Context, client *esa.Client, category string) (*esa.Post, error) {
	ref := index[client.TeamName()][category]
	if ref.Number != 0 {
		post, err := client.GetPost(ctx, ref.Number)
		if err == nil && post.Category == category {
			return post, nil
		}
		if err != nil && !errors.Is(err, esa.ErrNotFound) {
			return nil, apiError("取得", err)
		}
		// 削除・移動後に別の記事が作られていれば、番号を確認し直す。
	}

	found, err := findDailyPost(ctx, client, category)
	if err != nil {
		return nil, err
	}
	if ref.Number != 0 && (found == nil || found.Number == ref.Number) {
		return nil, fmt.Errorf("保存済みの記事 #%d を %s で確認できません。重複を避けるため新規作成しません", ref.Number, category)
	}
	if found == nil {
		if time.Now().Unix() < ref.PendingUntil {
			return nil, fmt.Errorf("前回の作成結果を確認できません。%s の記事を確認してください", category)
		}
		return nil, nil
	}
	current, err := client.GetPost(ctx, found.Number)
	if err != nil {
		return nil, apiError("取得", err)
	}
	if current.Category != category {
		return nil, fmt.Errorf("記事 #%d のカテゴリが対象と一致しません: %q (対象: %q)", current.Number, current.Category, category)
	}
	return current, nil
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

func (d dailyPosts) create(ctx context.Context, input esa.CreatePostInput) (*esa.Post, error) {
	team := d.client.TeamName()
	// POST中の強制終了や応答の喪失に備え、送信前に記録する。
	// リクエストの上限1分に検索反映の猶予1分を加え、失敗時の永久停止も避ける。
	pending := postRef{PendingUntil: time.Now().Add(2 * time.Minute).Unix()}
	if err := d.index.save(d.dir, team, input.Category, pending); err != nil {
		return nil, err
	}
	var status writeStatus
	post, err := d.client.CreatePost(context.WithValue(ctx, writeStatusKey{}, &status), input)
	if err != nil {
		if status.rejected() {
			if saveErr := d.index.save(d.dir, team, input.Category, postRef{}); saveErr != nil {
				return nil, errors.Join(apiError("作成", err), saveErr)
			}
		}
		return nil, apiError("作成", err)
	}
	// 投稿済みの操作を失敗として返すと、呼び出し元が同じメモを再送し得る。
	if err := d.index.save(d.dir, team, input.Category, postRef{Number: post.Number}); err != nil {
		fmt.Fprintf(d.warn, "Warning: 記事 #%d は作成済みですが、記事番号の保存に失敗しました。再投稿しないでください: %v\n", post.Number, err)
	}
	return post, nil
}
