package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/syou6162/esa-go/esa"
)

type rollbackRevisions struct {
	target   int
	expected int
}

func (o options) rollbackRevisions() (rollbackRevisions, error) {
	target, err := parsePositiveInt(o.revision, "復元先のリビジョン番号")
	if err != nil {
		return rollbackRevisions{}, err
	}
	expected, err := parsePositiveInt(o.expectedRevision, "確認済みの最新リビジョン番号")
	if err != nil {
		return rollbackRevisions{}, err
	}
	if target >= expected {
		return rollbackRevisions{}, errors.New("復元先には確認済みの最新版より前のリビジョンを指定してください")
	}
	return rollbackRevisions{target: target, expected: expected}, nil
}

// 記事全体の復元でも、タグの追加・削除には同じ許可リストを適用する。
// 順序だけの違いは無視し、変更しないタグには許可を求めない。
func checkRollbackTags(current, target []string) error {
	counts := make(map[string]int)
	for _, name := range current {
		counts[name]++
	}
	for _, name := range target {
		counts[name]--
	}
	for name, count := range counts {
		if count == 0 {
			delete(counts, name)
		}
	}
	if len(counts) == 0 {
		return nil
	}
	allowed, err := loadAllowedTags()
	if err != nil {
		return err
	}
	for _, tag := range allowed {
		delete(counts, tag.Name)
	}
	if len(counts) != 0 {
		return errors.New("許可されていないタグの変更を伴うため復元できません。list-allowed-tags で確認してください")
	}
	return nil
}

// 既存の書き込みロックを保持したまま、記事番号でのみ取得・復元する。
func (cmd command) restore(ctx context.Context, cfg config, warn io.Writer) (result, error) {
	post, err := cmd.readPost(ctx, cfg)
	if err != nil {
		return result{}, err
	}
	plan := cmd.rollback
	if post.RevisionNumber != plan.expected {
		return result{}, fmt.Errorf("記事 #%d の最新版が確認済みのリビジョン %d と一致しません。編集履歴を確認し直してください", post.Number, plan.expected)
	}
	target, err := scopedRevision(ctx, cfg.client, post, plan.target)
	if err != nil {
		return result{}, err
	}
	// APIでタグが欠落した場合、空配列とみなすと許可外の変更を見落とす。
	if post.Tags == nil || target.Tags == nil {
		return result{}, errors.New("タグを確認できないため復元できません")
	}
	if err := checkRollbackTags(post.Tags, target.Tags); err != nil {
		return result{}, err
	}

	// 別端末やWebからの更新はロックできない。対象版の取得中に変わっていないか再確認する。
	current, err := cmd.readPost(ctx, cfg)
	if err != nil {
		return result{}, err
	}
	if current.RevisionNumber != post.RevisionNumber || current.Category != post.Category ||
		current.Name != post.Name || current.BodyMD != post.BodyMD || current.WIP != post.WIP ||
		current.Tags == nil || !slices.Equal(current.Tags, post.Tags) {
		return result{}, errors.New("確認中に記事が変更されたため復元を中止しました。編集履歴を確認し直してください")
	}

	// WIPを省略するとesaは復元先の状態を引き継ぐ。現在の下書き・公開状態を維持する。
	var status writeStatus
	restored, err := cfg.client.RollbackRevision(context.WithValue(ctx, writeStatusKey{}, &status), esa.RollbackRevisionInput{
		PostNumber:     post.Number,
		RevisionNumber: plan.target,
		Message:        new(cmd.changeMessage(fmt.Sprintf("リビジョン %d に復元", plan.target))),
		WIP:            &current.WIP,
	})
	if err != nil || restored.RevisionNumber <= plan.expected || (restored.Category != "" && restored.Category != post.Category) {
		// POST後は応答が壊れていても復元済みの可能性がある。応答本文や変更理由は出力しない。
		var detail string
		if status != 0 {
			detail = fmt.Sprintf(" (HTTP %d)", status)
		}
		return result{}, fmt.Errorf("記事 #%d の復元結果を確認できません%s。再送せず list-revisions -p %d で履歴を確認してください。-c を使った場合は同じ値を指定してください", post.Number, detail, post.Number)
	}
	if restored.RevisionNumber-plan.expected > 1 {
		fmt.Fprintf(warn, "Warning: 記事 #%d は復元済みですが、リビジョンが %d から %d に進みました。ほかの変更を上書きした可能性があります。再送せず編集履歴を確認してください。\n", post.Number, plan.expected, restored.RevisionNumber)
	}
	if restored.URL == "" {
		restored.URL = post.URL
	}
	return result{post: restored, rollback: plan}, nil
}
