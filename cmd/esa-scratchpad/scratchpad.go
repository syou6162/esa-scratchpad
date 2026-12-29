package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/syou6162/esa-go/esa"
	"github.com/syou6162/esa-go/scratchpad"
)

type result struct {
	allowedTags []allowedTag
	changed     bool
	post        *esa.Post
	timestamp   scratchpad.TimestampID
	message     string
	operation   string
	entries     []entrySummary
	text        string
	history     *revisionPage
	revision    *revisionDetail
	rollback    rollbackRevisions
}

type command struct {
	tag              esa.Tag
	action           string
	date             time.Time
	postNumber       int
	expectedRevision int
	timestamp        scratchpad.TimestampID
	text             string
	name             string
	images           []string
	changeReason     string
	matchLine        string
	rollback         rollbackRevisions
}

func (o options) execute(ctx context.Context, now time.Time, stderr io.Writer) (result, error) {
	if o.action == "list-allowed-tags" {
		tags, err := loadAllowedTags()
		return result{allowedTags: tags}, err
	}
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

	if o.flags.Changed("change-reason") && o.changeReason == "" {
		return result{}, errors.New("変更理由は空にできません")
	}
	cmd := command{action: o.action, date: now, name: o.name, changeReason: o.changeReason}
	switch o.action {
	case "add", "edit", "upsert":
		cmd.matchLine = o.matchLine
		cmd.text, err = o.readText()
	case "rename":
		err = validateTitle(o.name)
	case "add-tag", "remove-tag":
		cmd.tag, err = permittedTag(o.tag)
	case "rollback":
		cmd.rollback, err = o.rollbackRevisions()
	}
	if err != nil {
		return result{}, err
	}

	if o.flags.Changed("timestamp") {
		cmd.timestamp, err = scratchpad.ParseTimestampID(o.timestamp)
		if err != nil {
			return result{}, fmt.Errorf("タイムスタンプIDが不正です: %w", err)
		}
	} else if o.action == "add" || o.action == "upsert" {
		cmd.timestamp = scratchpad.NewTimestampIDFromTime(now)
	}
	if o.flags.Changed("date") {
		cmd.date, err = time.ParseInLocation(time.DateOnly, o.date, now.Location())
		if err != nil {
			return result{}, fmt.Errorf("日付の形式が不正です (YYYY-MM-DD): %w", err)
		}
	}
	if o.flags.Changed("post-number") {
		cmd.postNumber, err = parsePositiveInt(o.postNumber, "記事番号")
		if err != nil {
			return result{}, err
		}
	}
	if o.action != "rollback" && o.flags.Changed("expected-revision") {
		cmd.expectedRevision, err = parsePositiveInt(o.expectedRevision, "確認済みの最新リビジョン番号")
		if err != nil {
			return result{}, err
		}
	}
	switch cmd.action {
	case "list", "get", "get-post", "list-tags":
		return cmd.read(ctx, cfg)
	case "list-revisions", "get-revision":
		return o.readRevisions(ctx, cfg, cmd)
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
	// 検証や画像のローカルコピーで他のCLIを待たせない。記事を特定する
	// 前にロックを取り、画像送信・記事保存・番号の記録まで保持する。
	dir, err := stateDir()
	if err != nil {
		return result{}, err
	}
	lock, err := acquireWriteLock(ctx, dir)
	if err != nil {
		return result{}, err
	}
	defer lock.Close()
	if cmd.action == "rollback" {
		return cmd.restore(ctx, cfg, stderr)
	}
	posts := dailyPosts{client: cfg.client, dir: dir, warn: stderr}
	return cmd.apply(ctx, cfg, posts)
}

const dayPathLayout = "2006/01/02"

func (cmd command) category(prefix string) string {
	return prefix + "/" + cmd.date.Format(dayPathLayout)
}

func parseEntries(post *esa.Post) (scratchpad.Entries, error) {
	if post == nil {
		return nil, nil
	}
	entries, err := scratchpad.ParseEntries(post.BodyMD)
	if err != nil {
		return nil, fmt.Errorf("本文パースエラー (IDの重複や区切りを確認してください): %w", err)
	}
	return entries, nil
}

func (cmd command) changeMessage(operation string) string {
	if cmd.changeReason == "" {
		return operation
	}
	return operation + ": " + cmd.changeReason
}

func (cmd command) apply(ctx context.Context, cfg config, posts dailyPosts) (result, error) {
	post, err := cmd.lookupForWrite(ctx, cfg, &posts)
	if err != nil {
		return result{}, err
	}
	switch cmd.action {
	case "rename", "add-tag", "remove-tag":
		return cmd.updateMetadata(ctx, cfg, post, posts.warn)
	}

	entries, err := parseEntries(post)
	if err != nil {
		return result{}, err
	}
	var operation string
	if cmd.action == "upsert" {
		// ロック中に対象を確定し、以降は add / edit と同じ採番・保存処理を使う。
		found, err := findByLine(entries, cmd.matchLine)
		if err != nil {
			return result{}, err
		}
		switch {
		case found == nil:
			cmd.action, operation = "add", "created"
		case found.Text == cmd.text:
			return result{post: post, timestamp: found.TimestampID, operation: "unchanged", message: "本文に変更はありません"}, nil
		default:
			cmd.action, operation = "edit", "updated"
			cmd.timestamp = found.TimestampID
		}
	}
	// 実際に更新するときだけ、画像送信前に3方向マージの基準を確認する。
	if post != nil && (post.RevisionNumber <= 0 || strings.TrimSpace(post.UpdatedBy.ScreenName) == "") {
		return result{}, errors.New("変更前のリビジョン番号と最終更新者を確認できないため本文を更新できません")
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
		if err := checkAfterUpload(ctx, cfg.client, cmd.category(cfg.prefix), post); err != nil {
			return result{}, err
		}
	}
	if post == nil {
		created, err := posts.create(ctx, esa.CreatePostInput{
			Name: cfg.postName, Category: cmd.category(cfg.prefix), BodyMD: scratchpad.Entries{entry}.Body(),
			Tags: withWeekday(nil, cmd.date), Message: cmd.changeMessage("新規作成"),
		})
		if err != nil {
			return result{}, err
		}
		return result{post: created, timestamp: entry.TimestampID, operation: operation, message: "エントリを投稿しました"}, nil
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
	updated, err := cmd.saveEntries(ctx, cfg, post, entries.Body(), cmd.changeMessage(message), posts.warn)
	if err != nil {
		return result{}, err
	}
	if cmd.matchLine != "" && !matchesUpsertTarget(updated.BodyMD, cmd.matchLine, entry.TimestampID) {
		return result{}, fmt.Errorf("記事 #%d の更新後に識別行とタイムスタンプIDから対象を一意に確認できません。再送せず get-post と list-revisions で本文と履歴を確認してください", post.Number)
	}
	return result{post: updated, timestamp: entry.TimestampID, operation: operation, message: success}, nil
}

func (cmd command) saveEntries(ctx context.Context, cfg config, post *esa.Post, body, message string, warn io.Writer) (*esa.Post, error) {
	// GET 後の別端末の編集を保持するため、整形前の本文をマージの基準にする。
	// 最後のメモを削除するときも空の body_md を送る。
	fields := map[string]any{
		"body_md": body, "message": message,
		"original_revision": map[string]any{
			"body_md": post.BodyMD, "number": post.RevisionNumber, "user": post.UpdatedBy.ScreenName,
		},
	}
	// タグは配列ごと置換される。日付指定で曜日を補う場合だけ送り、一覧の欠落は空とみなさない。
	if cmd.postNumber == 0 && post.Tags != nil {
		if tags := withWeekday(post.Tags, cmd.date); len(tags) != len(post.Tags) {
			fields["tags"] = tags
		}
	}
	updated, err := cfg.patchPost(ctx, post.Number, fields)
	if err != nil {
		return nil, apiError("更新", err)
	}
	if updated.Overlapped {
		return nil, fmt.Errorf("記事 #%d の本文が競合しました。競合した内容が保存されている可能性があります。再送せず get-post と list-revisions で本文と履歴を確認してください", post.Number)
	}
	if err := checkUpdate(post, updated, post.RevisionNumber, "本文", warn); err != nil {
		return nil, err
	}
	return updated, nil
}

func checkUpdate(post, updated *esa.Post, expectedRevision int, field string, warn io.Writer) error {
	if updated.Number != post.Number {
		return fmt.Errorf("%s更新応答の記事番号が対象と異なります。再送せず編集履歴を確認してください", field)
	}
	if updated.Category != "" && updated.Category != post.Category {
		return fmt.Errorf("%s更新応答のカテゴリが対象と異なります。再送せず編集履歴を確認してください", field)
	}
	if expectedRevision != 0 && updated.RevisionNumber <= expectedRevision {
		return fmt.Errorf("記事 #%d の%s更新後の版を確認できません。再送せず編集履歴を確認してください", post.Number, field)
	}
	// GET と PATCH の間に別端末から書き込まれても、自動で再送しない。
	if post.RevisionNumber > 0 && updated.RevisionNumber-post.RevisionNumber > 1 {
		fmt.Fprintf(warn, "Warning: 記事 #%d の%sは更新済みですが、リビジョンが %d から %d に進みました。別の編集が行われた可能性があります。再送せず更新結果と編集履歴を確認してください。\n", post.Number, field, post.RevisionNumber, updated.RevisionNumber)
	}
	return nil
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
	case "edit", "delete", "get":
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
func checkAfterUpload(ctx context.Context, client *esa.Client, newCategory string, before *esa.Post) error {
	if before == nil {
		current, err := findDailyPost(ctx, client, newCategory)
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
	if current.Category != before.Category || current.RevisionNumber != before.RevisionNumber ||
		current.UpdatedBy.ScreenName != before.UpdatedBy.ScreenName || current.BodyMD != before.BodyMD || !slices.Equal(current.Tags, before.Tags) {
		return errors.New("画像のアップロード中に記事が変更されたため更新を中止しました")
	}
	return nil
}

var weekdays = []string{"日曜日", "月曜日", "火曜日", "水曜日", "木曜日", "金曜日", "土曜日"}

func withWeekday(tags []string, date time.Time) []string {
	for _, tag := range tags {
		if slices.Contains(weekdays, tag) {
			return tags
		}
	}
	return append(tags, weekdays[date.Weekday()])
}
