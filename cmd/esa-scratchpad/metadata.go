package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/syou6162/esa-go/esa"
)

// 本文を読んでから決めた変更は、ロック取得後の最新版に対してだけ行う。
// 既にタグが付いている場合も、版が違えば判断をやり直す必要がある。
func (cmd command) updateMetadata(ctx context.Context, client *esa.Client, post *esa.Post, warn io.Writer) (result, error) {
	if cmd.expectedRevision != 0 && post.RevisionNumber != cmd.expectedRevision {
		return result{}, fmt.Errorf("記事 #%d の最新版 (%d) が確認済みのリビジョン %d と一致しません。get-post で内容を確認し直してください", post.Number, post.RevisionNumber, cmd.expectedRevision)
	}
	var updated result
	var err error
	field := "タグ"
	if cmd.action == "rename" {
		field = "タイトル"
		updated, err = cmd.rename(ctx, client, post)
	} else {
		updated, err = cmd.updateTag(ctx, client, post)
	}
	if err != nil || !updated.changed {
		return updated, err
	}
	if updated.post.Number != post.Number {
		return result{}, fmt.Errorf("%s更新応答の記事番号が対象と異なります。再送せず編集履歴を確認してください", field)
	}
	if updated.post.Category != "" && updated.post.Category != post.Category {
		return result{}, fmt.Errorf("%s更新応答のカテゴリが対象と異なります。再送せず編集履歴を確認してください", field)
	}
	if cmd.expectedRevision != 0 && updated.post.RevisionNumber <= cmd.expectedRevision {
		return result{}, fmt.Errorf("記事 #%d の%s更新後の版を確認できません。再送せず編集履歴を確認してください", post.Number, field)
	}
	// GET と PATCH の間に別端末から書き込まれても、自動で再送しない。
	if post.RevisionNumber > 0 && updated.post.RevisionNumber-post.RevisionNumber > 1 {
		fmt.Fprintf(warn, "Warning: 記事 #%d の%sは更新済みですが、リビジョンが %d から %d に進みました。別の%s変更を上書きした可能性があります。再送せず編集履歴を確認してください。\n", post.Number, field, post.RevisionNumber, updated.post.RevisionNumber, field)
	}
	return updated, nil
}

func (cmd command) rename(ctx context.Context, client *esa.Client, post *esa.Post) (result, error) {
	// esa-go の UpdatePostName は常に wip=false を送る。
	if post.WIP {
		return result{}, errors.New("下書きの公開を避けるためタイトルを変更できません")
	}
	renamed, err := client.UpdatePostName(ctx, esa.UpdatePostNameInput{
		PostNumber: post.Number, Name: cmd.name, Message: cmd.changeMessage("タイトル変更"),
	})
	if err != nil {
		return result{}, apiError("更新", err)
	}
	return result{post: renamed, changed: true, message: "タイトルを変更しました"}, nil
}
