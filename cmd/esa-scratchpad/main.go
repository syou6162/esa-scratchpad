// Command esa-scratchpad manages timestamped entries in daily esa posts.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/pflag"
	"github.com/syou6162/esa-go/scratchpad"
)

const usage = `esa.io ラクガキ帳 CLI ツール

Usage: esa-scratchpad <command> [options]

  list               エントリを新しい順に一覧表示
  get                指定したエントリの本文を取得
  get-post           日別記事の全文・タイトル・タグを取得
  add                エントリを投稿
  upsert             本文中の識別行でエントリを追加または更新
  edit               エントリを修正
  delete             エントリを削除
  rename             タイトルを変更
  list-tags          記事のタグを一覧表示
  list-allowed-tags  追加・削除を許可したタグを一覧表示
  add-tag            記事にタグを追加
  remove-tag         記事からタグを削除
  list-revisions     記事の変更履歴を新しい順に表示
  get-revision       指定した版の本文と差分を取得
  rollback           記事全体を指定した過去の版に復元

各コマンドのオプションは esa-scratchpad <command> --help で確認できます。
`

var jst = time.FixedZone("JST", 9*60*60)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	if args[0] == "help" && len(args) == 2 {
		args = []string{args[1], "--help"}
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}

	opts, err := parseOptions(args, stdout)
	if errors.Is(err, pflag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 2
	}

	now := time.Now().In(jst)
	// JSONモードのエラーはstderr全体が1つのJSONになるよう、成功時だけ警告を出す。
	var warnings strings.Builder
	warn := stderr
	if opts.json {
		warn = &warnings
	}
	res, err := opts.execute(context.Background(), now, warn)
	if err != nil {
		opts.printError(stderr, err)
		return 1
	}
	if opts.json {
		fmt.Fprint(stderr, warnings.String())
		return writeJSON(stdout, stderr, res.jsonData(opts.action))
	}
	res.print(stdout, opts.action)
	return 0
}

type options struct {
	action, date, prefix, timestamp  string
	text, textFile, name, postNumber string
	tag, changeReason, matchLine     string
	revision, page, perPage          string
	expectedRevision                 string
	attachments                      []attachment
	json                             bool
	flags                            *pflag.FlagSet
}

func parseOptions(args []string, stdout io.Writer) (options, error) {
	fs := pflag.NewFlagSet("esa-scratchpad "+args[0], pflag.ContinueOnError)
	fs.SetOutput(stdout)
	o := options{action: args[0], flags: fs}
	if o.action != "list-allowed-tags" && o.action != "rollback" {
		fs.StringVarP(&o.date, "date", "d", "", "対象日付 (YYYY-MM-DD、デフォルトはJSTの今日)")
	}
	if o.action != "list-allowed-tags" {
		fs.StringVarP(&o.prefix, "category-prefix", "c", "", "カテゴリプレフィックス")
	}
	fs.BoolVar(&o.json, "json", false, "JSON形式で出力")
	switch o.action {
	case "list-allowed-tags":
		// ローカル設定を表示するだけなので --json のみ。
	case "list-revisions":
		fs.StringVar(&o.page, "page", "", "履歴のページ番号 (1以上)")
		fs.StringVar(&o.perPage, "per-page", "", "1ページの履歴件数 (1〜100)")
	case "get-revision":
		fs.StringVarP(&o.revision, "revision-number", "r", "", "リビジョン番号 (必須)")
	case "rollback":
		fs.StringVarP(&o.postNumber, "post-number", "p", "", "復元する記事番号 (必須)")
		fs.StringVarP(&o.revision, "revision-number", "r", "", "記事全体の復元先のリビジョン番号 (必須)")
		fs.StringVar(&o.expectedRevision, "expected-revision", "", "確認済みの最新リビジョン番号 (必須)")
	case "add-tag", "remove-tag":
		fs.StringVar(&o.tag, "tag", "", "タグ名 (必須)")
	case "list", "get", "get-post", "list-tags":
		// 対象記事の指定は共通。
	case "add", "edit", "upsert":
		fs.StringVar(&o.text, "text", "", "投稿テキスト")
		fs.StringVar(&o.textFile, "text-file", "", "テキストファイルのパス")
		if o.action == "upsert" {
			fs.StringVar(&o.matchLine, "match-line", "", "本文に1行だけ含める識別行 (必須、完全一致でメモ全体を置換)")
		} else {
			fs.StringArray("image", nil, "添付する画像のパス (複数回指定可、editでテキストを省略すると既存の本文に追記)")
			fs.StringArray("video", nil, "添付する動画のパス (複数回指定可、editでテキストを省略すると既存の本文に追記)")
		}
	case "delete":
		// 対象記事とタイムスタンプは共通のオプションで指定する。
	case "rename":
		fs.StringVar(&o.name, "name", "", "新しいタイトル (必須)")
	default:
		return o, fmt.Errorf("不明なコマンド: %s", o.action)
	}
	switch o.action {
	case "add", "upsert", "edit", "delete", "rename", "add-tag", "remove-tag":
		fs.StringVar(&o.expectedRevision, "expected-revision", "", "確認済みの最新リビジョン番号 (--post-number と併用)")
		fallthrough
	case "list", "get", "get-post", "list-tags", "list-revisions", "get-revision":
		fs.StringVarP(&o.postNumber, "post-number", "p", "", "既存の日別記事の番号 (新規作成せず、--date と併用不可)")
	}
	switch o.action {
	case "add", "upsert", "edit", "delete", "rename", "rollback":
		fs.StringVar(&o.changeReason, "change-reason", "", "esaの変更履歴に記録する理由")
	}
	needsTimestamp := o.action == "edit" || o.action == "delete" || o.action == "get"
	if needsTimestamp {
		fs.StringVarP(&o.timestamp, "timestamp", "t", "", "タイムスタンプID (HHMMSSffffff、必須)")
	} else if o.action == "add" || o.action == "upsert" {
		fs.StringVarP(&o.timestamp, "timestamp", "t", "", "新規追加時のタイムスタンプID (HHMMSSffffff)")
	}
	// pflagは値を省略すると次のオプションを値として消費する。
	// 例: edit --text --help で本文を「--help」に置換させない。
	for i, arg := range args[1:] {
		if !utf8.ValidString(arg) {
			return o, errors.New("引数はUTF-8で指定してください")
		}
		// pflagは値のない短縮形 -c= をカテゴリ名「=」として解釈する。
		if arg == "-c=" {
			return o, errors.New("-c の値が必要です")
		}
		if arg != "-" && strings.HasPrefix(arg, "-") {
			if prev := args[i]; takesValue(fs, prev) {
				return o, fmt.Errorf("%s の値が必要です", prev)
			}
		}
	}
	counts := map[attachmentKind]int{}
	err := fs.ParseAll(args[1:], func(f *pflag.Flag, value string) error {
		if f.Changed && f.Name != "image" && f.Name != "video" {
			return fmt.Errorf("--%s は複数回指定できません", f.Name)
		}
		if err := fs.Set(f.Name, value); err != nil {
			return err
		}
		// 画像・動画が混在しても、コマンドラインの指定順を保つ。
		var kind attachmentKind
		switch f.Name {
		case "image":
			kind = imageAttachment
		case "video":
			kind = videoAttachment
		default:
			return nil
		}
		counts[kind]++
		o.attachments = append(o.attachments, attachment{path: value, kind: kind, number: counts[kind]})
		return nil
	})
	if err != nil {
		return o, err
	}
	if fs.NArg() != 0 {
		return o, fmt.Errorf("不要な引数: %s", fs.Arg(0))
	}
	if fs.Changed("date") && fs.Changed("post-number") {
		return o, errors.New("--date と --post-number は併用できません")
	}
	if o.action == "upsert" && !fs.Changed("match-line") {
		return o, errors.New("--match-line が必要です")
	}
	if o.action == "rollback" && (!fs.Changed("post-number") || !fs.Changed("expected-revision")) {
		return o, errors.New("rollback には --post-number と --expected-revision が必要です")
	}
	if fs.Changed("expected-revision") && !fs.Changed("post-number") {
		return o, errors.New("--expected-revision には --post-number が必要です")
	}
	if (o.action == "get-revision" || o.action == "rollback") && !fs.Changed("revision-number") {
		return o, errors.New("--revision-number が必要です")
	}
	if needsTimestamp && !fs.Changed("timestamp") {
		return o, errors.New("--timestamp が必要です")
	}
	if (o.action == "add-tag" || o.action == "remove-tag") && !fs.Changed("tag") {
		return o, errors.New("--tag が必要です")
	}
	if o.action == "rename" && !fs.Changed("name") {
		return o, errors.New("--name が必要です")
	}
	return o, nil
}

// 値を要求するフラグは登録情報を使って判定する。--text=--help などは値を指定済み。
func takesValue(fs *pflag.FlagSet, arg string) bool {
	var f *pflag.Flag
	if name, ok := strings.CutPrefix(arg, "--"); ok {
		f = fs.Lookup(name)
	} else if len(arg) == 2 && arg[0] == '-' {
		f = fs.ShorthandLookup(arg[1:])
	}
	return f != nil && f.NoOptDefVal == ""
}

func (o options) printError(w io.Writer, err error) {
	if o.json {
		data := map[string]any{"success": false, "action": o.action, "error": err.Error()}
		if errors.Is(err, errLockTimeout) {
			data["error"] = "lock_timeout"
			data["message"] = errLockTimeout.Error()
			data["retryable"] = true
		} else if validation, ok := errors.AsType[*scratchpad.ValidationError](err); ok {
			data["error"] = "バリデーションエラー"
			data["issues"] = validation.Issues
		}
		writeJSON(w, w, data)
	} else if validation, ok := errors.AsType[*scratchpad.ValidationError](err); ok {
		for _, issue := range validation.Issues {
			fmt.Fprintln(w, "Validation:", issue)
		}
	} else {
		fmt.Fprintln(w, "Error:", err)
	}
}

func writeJSON(w, stderr io.Writer, data map[string]any) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	return 0
}
