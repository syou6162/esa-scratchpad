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

  add      エントリを投稿
  edit     エントリを修正
  delete   エントリを削除
  rename   タイトルを変更

各コマンドのオプションは esa-scratchpad <command> --help で確認できます。
`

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

	now := time.Now().In(time.FixedZone("JST", 9*60*60))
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
		data := map[string]any{
			"action": opts.action, "success": true,
			"post_number": res.post.Number, "post_url": res.post.URL,
		}
		if !res.timestamp.IsZero() {
			data["timestamp_id"] = res.timestamp.String()
		}
		return writeJSON(stdout, stderr, data)
	}
	fmt.Fprintf(stdout, "✓ %s\n  投稿: %s\n", res.message, res.post.URL)
	if !res.timestamp.IsZero() {
		fmt.Fprintln(stdout, "  タイムスタンプ:", res.timestamp.DisplayTime())
	}
	return 0
}

type options struct {
	action, date, prefix, timestamp string
	text, textFile, name            string
	images                          []string
	json                            bool
	flags                           *pflag.FlagSet
}

func parseOptions(args []string, stdout io.Writer) (options, error) {
	fs := pflag.NewFlagSet("esa-scratchpad "+args[0], pflag.ContinueOnError)
	fs.SetOutput(stdout)
	o := options{action: args[0], flags: fs}
	fs.StringVarP(&o.date, "date", "d", "", "対象日付 (YYYY-MM-DD、デフォルトはJSTの今日)")
	fs.StringVarP(&o.prefix, "category-prefix", "c", "", "カテゴリプレフィックス")
	fs.BoolVar(&o.json, "json", false, "JSON形式で出力")
	switch o.action {
	case "add", "edit":
		fs.StringVar(&o.text, "text", "", "投稿テキスト")
		fs.StringVar(&o.textFile, "text-file", "", "テキストファイルのパス")
		fs.StringArrayVar(&o.images, "image", nil, "添付する画像のパス (複数回指定可、editで画像のみ指定すると既存の本文に追記)")
		fallthrough
	case "delete":
		fs.StringVarP(&o.timestamp, "timestamp", "t", "", "タイムスタンプID (HHMMSSffffff、add以外は必須)")
	case "rename":
		fs.StringVar(&o.name, "name", "", "新しいタイトル (必須)")
	default:
		return o, fmt.Errorf("不明なコマンド: %s", o.action)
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
			switch prev := args[i]; prev {
			case "--text", "--text-file", "--image", "--name", "--date", "-d", "--category-prefix", "-c", "--timestamp", "-t":
				return o, fmt.Errorf("%s の値が必要です", prev)
			}
		}
	}
	err := fs.ParseAll(args[1:], func(f *pflag.Flag, value string) error {
		if f.Changed && f.Name != "image" {
			return fmt.Errorf("--%s は複数回指定できません", f.Name)
		}
		return fs.Set(f.Name, value)
	})
	if err != nil {
		return o, err
	}
	if fs.NArg() != 0 {
		return o, fmt.Errorf("不要な引数: %s", fs.Arg(0))
	}
	if (o.action == "edit" || o.action == "delete") && !fs.Changed("timestamp") {
		return o, errors.New("--timestamp が必要です")
	}
	if o.action == "rename" && !fs.Changed("name") {
		return o, errors.New("--name が必要です")
	}
	return o, nil
}

func (o options) printError(w io.Writer, err error) {
	var validation *scratchpad.ValidationError
	if o.json {
		data := map[string]any{"success": false, "action": o.action, "error": err.Error()}
		if errors.Is(err, errLockTimeout) {
			data["error"] = "lock_timeout"
			data["message"] = errLockTimeout.Error()
			data["retryable"] = true
		} else if errors.As(err, &validation) {
			data["error"] = "バリデーションエラー"
			data["issues"] = validation.Issues
		}
		writeJSON(w, w, data)
	} else if errors.As(err, &validation) {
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
