package main

import (
	"context"
	"io"

	"github.com/syou6162/esa-go/esa"
)

func (cmd command) updateMetadata(ctx context.Context, cfg config, post *esa.Post, warn io.Writer) (result, error) {
	var updated result
	var err error
	field := "タグ"
	if cmd.action == "rename" {
		field = "タイトル"
		updated, err = cmd.rename(ctx, cfg, post)
	} else {
		updated, err = cmd.updateTag(ctx, cfg.client, post)
	}
	if err != nil || !updated.changed {
		return updated, err
	}
	if err := checkUpdate(post, updated.post, cmd.expectedRevision, field, warn); err != nil {
		return result{}, err
	}
	return updated, nil
}

func (cmd command) rename(ctx context.Context, cfg config, post *esa.Post) (result, error) {
	renamed, err := cfg.patchPost(ctx, post.Number, map[string]any{
		"name": cmd.name, "message": cmd.changeMessage("タイトル変更"),
	})
	if err != nil {
		return result{}, apiError("更新", err)
	}
	return result{post: renamed, changed: true, message: "タイトルを変更しました"}, nil
}
