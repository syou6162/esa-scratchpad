package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/syou6162/esa-go/esa"
)

type revisionSummary struct {
	Number    int    `json:"revision_number"`
	UpdatedAt string `json:"updated_at"`
	UpdatedBy string `json:"updated_by"`
	Message   string `json:"revision_message"`
}

type revisionPage struct {
	revisions                     []revisionSummary
	prev, next                    *int
	page, perPage, total, omitted int
}

type revisionDetail struct {
	revisionSummary
	title, body, diff string
	tags              []string
	diffOmitted       bool
}

func summarizeRevision(rev esa.Revision) (revisionSummary, error) {
	at, err := time.Parse(time.RFC3339, rev.UpdatedAt)
	if err != nil {
		return revisionSummary{}, fmt.Errorf("リビジョン %d の更新日時が不正です", rev.Number)
	}
	return revisionSummary{
		Number: rev.Number, UpdatedAt: at.In(jst).Format("2006-01-02 15:04 JST"),
		UpdatedBy: rev.CreatedBy.ScreenName, Message: rev.Message,
	}, nil
}

func (o options) readRevisions(ctx context.Context, cfg config, cmd command) (result, error) {
	if cmd.action == "get-revision" {
		number, err := parsePositiveInt(o.revision, "リビジョン番号")
		if err != nil {
			return result{}, err
		}
		post, err := cmd.readPost(ctx, cfg)
		if err != nil {
			return result{}, err
		}
		return getRevision(ctx, cfg.client, post, number)
	}

	var in esa.ListRevisionsInput
	var err error
	if o.flags.Changed("page") {
		in.Page, err = parsePositiveInt(o.page, "ページ番号")
		if err != nil {
			return result{}, err
		}
	}
	if o.flags.Changed("per-page") {
		in.PerPage, err = parsePositiveInt(o.perPage, "1ページの件数")
		if err != nil {
			return result{}, err
		}
		if in.PerPage > esa.MaxSearchPerPage {
			return result{}, fmt.Errorf("1ページの件数は%d以下で指定してください", esa.MaxSearchPerPage)
		}
	}
	post, err := cmd.readPost(ctx, cfg)
	if err != nil {
		return result{}, err
	}
	in.PostNumber = post.Number
	list, err := cfg.client.ListRevisions(ctx, in)
	if err != nil {
		return result{}, apiError("リビジョン一覧取得", err)
	}
	page := &revisionPage{
		revisions: make([]revisionSummary, 0, len(list.Revisions)),
		prev:      list.PrevPage, next: list.NextPage,
		page: cmp.Or(list.Page, in.Page), perPage: cmp.Or(list.PerPage, in.PerPage), total: list.TotalCount,
	}
	for _, rev := range list.Revisions {
		// 別カテゴリから移動した記事では、変更理由だけでも以前の内容が分かる。
		if rev.Category != post.Category {
			page.omitted++
			continue
		}
		summary, err := summarizeRevision(rev)
		if err != nil {
			return result{}, err
		}
		page.revisions = append(page.revisions, summary)
	}
	slices.SortFunc(page.revisions, func(a, b revisionSummary) int {
		return cmp.Compare(b.Number, a.Number)
	})
	return result{post: post, history: page}, nil
}

func scopedRevision(ctx context.Context, client *esa.Client, post *esa.Post, number int) (*esa.Revision, error) {
	in := esa.GetRevisionInput{PostNumber: post.Number, RevisionNumber: number}
	rev, err := client.GetRevision(ctx, in)
	if errors.Is(err, esa.ErrNotFound) {
		return nil, fmt.Errorf("記事 #%d のリビジョン %d が見つかりません", post.Number, number)
	}
	if err != nil {
		return nil, apiError("リビジョン取得", err)
	}
	if rev.Category != post.Category {
		return nil, errors.New("指定した版は現在の記事と同じカテゴリにありません")
	}
	return rev, nil
}

func getRevision(ctx context.Context, client *esa.Client, post *esa.Post, number int) (result, error) {
	rev, err := scopedRevision(ctx, client, post, number)
	if err != nil {
		return result{}, err
	}
	summary, err := summarizeRevision(*rev)
	if err != nil {
		return result{}, err
	}
	detail := &revisionDetail{
		revisionSummary: summary, title: rev.Name, tags: rev.Tags, body: rev.BodyMD,
	}
	// 差分には直前の版にしかない文章も含まれる。両方のカテゴリを確認できたときだけ返す。
	if rev.Diff != "" {
		detail.diffOmitted = true
		if number > 1 {
			in := esa.GetRevisionInput{PostNumber: post.Number, RevisionNumber: number - 1}
			prev, err := client.GetRevision(ctx, in)
			if err != nil && !errors.Is(err, esa.ErrNotFound) {
				return result{}, apiError("直前のリビジョン取得", err)
			}
			if err == nil && prev.Category == post.Category {
				detail.diff = rev.Diff
				detail.diffOmitted = false
			}
		}
	}
	return result{post: post, revision: detail}, nil
}
