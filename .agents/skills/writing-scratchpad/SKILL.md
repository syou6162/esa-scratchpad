---
name: writing-scratchpad
description: esa.ioのラクガキ帳でメモの一覧表示・取得・投稿・編集・削除、パーマリンクの取得、記事のタイトル変更・タグ管理・編集履歴の確認を行うためのesa-scratchpad CLIの使い方とフォーマット制約・品質ガイドライン。
---

## 前提

- `esa-scratchpad` コマンドはPATHに入っており即実行可能。投稿のためのリポジトリ取得やビルドは不要

## 必要な環境変数

`list-allowed-tags` は `ESA_SCRATCHPAD_ALLOWED_TAGS` だけを参照する。ほかのコマンドには次の必須項目が必要。

| 変数名 | 必須 | 説明 |
|--------|------|------|
| ESA_SCRATCHPAD_ACCESS_TOKEN | Yes | esa.io API アクセストークン (記事や編集履歴の取得にはread権限、書き込みにはwrite権限も必要) |
| ESA_TEAM_NAME | Yes | esa.io チーム名 |
| ESA_CATEGORY_PREFIX | Yes | カテゴリプレフィックス(例: devin.ai/ラクガキ帳) |
| ESA_SCRATCHPAD_ALLOWED_TAGS | No | 追加・削除を許可するタグのJSON配列。未設定または `[]` なら変更不可 |

## フォーマット制約

- `---`(区切り線)禁止
- `#`〜`######`(Markdown見出し)禁止
- `**太字**` 禁止
- 全角コロン(：)禁止 → 半角コロン(:)を使うこと
- 全角括弧(（）)禁止 → 半角括弧(())を使うこと
- 冒頭行にマークダウンリスト記法(`-` / `*`)禁止(2行目以降はOK)

## 品質ガイドライン

- 時刻はシステムが自動挿入するため、冒頭に「22:00」などと書く必要はない
- 日付もesa.ioで自動付与されるため、書く必要はない
- 箇条書きを使って情報を構造化すること
- 調査をした場合などは元記事へのリンクをmarkdownリンクとして入れること
- omiの会話ログをメモする場合、ConversationIDを必ず明記すること(省略せずフルUUID)

## 日付/時刻の扱い

- 投稿前に必ず `date '+%Y-%m-%d %H:%M %Z' --date='TZ="Asia/Tokyo" now'` を実行してJSTの現在日時を確認すること
- `--date`の日付計算は必ずJST(Asia/Tokyo)基準で行うこと

## CLIコマンド

`add`、`edit`、`delete`、`rename` には毎回 `--change-reason` を付け、依頼に基づいて変更が必要な理由を一文で書く。理由はそのままesaの編集履歴に残るため、認証情報を含めない。タグ操作には指定しない。

```bash
# 一覧の first_line から候補を選び、同じ日の timestamp_id で本文を確認
esa-scratchpad list --date 2026-05-18 --json
esa-scratchpad get --date 2026-05-18 --timestamp 185700000000 --json

# 書き込み
esa-scratchpad add --text "メモ内容" --change-reason "打ち合わせの決定事項を残すため" --json

# 日付とタイムスタンプを指定して書き込み
esa-scratchpad add --text "メモ内容" --date 2026-05-18 --timestamp 185700000000 \
  --change-reason "当日記録し忘れた調査結果を補うため" --json

# 編集・削除は確認した日付とIDを day と timestamp_id に設定し、依頼された操作だけを実行
esa-scratchpad edit --date "$day" --timestamp "$timestamp_id" --text "修正内容" \
  --change-reason "主催者から開始時刻の訂正が届いたため" --json

# 削除
esa-scratchpad delete --date "$day" --timestamp "$timestamp_id" --change-reason "同じメモを二重に投稿したため" --json

# タイトル変更
esa-scratchpad rename --name "新しいタイトル" --change-reason "日報の主題が一覧で分かるようにするため" --json
```

- `list` の `entries` は新しい順。`display_time` は分単位なので、対象の特定には12桁の `timestamp_id` を先頭の0も含めて使う。`get` の `text` は時刻アンカーを除いたMarkdown本文で、画像も含む
- 日付を省略するとJSTの今日が対象。日付での読み取りは保存済みの記事番号を優先し、番号がなければ検索する。`list` と `get` は書き込みロックを取得せず、状態ファイルを変更しない
- `entries: []` はメモがない記事、`text: ""` は本文が空のメモを示す。記事やIDが見つからない場合はエラーになる。対象を確認できないまま編集・削除しない

## 記事の編集履歴の調査

```bash
# 調べたい日の記事を確認。記事番号が分かる場合は --date の代わりに -p を使う
esa-scratchpad list-revisions --date 2026-05-18 --per-page 20 --json

# 一覧の post_number と revisions 内の revision_number に置き換える
esa-scratchpad get-revision -p 12345 -r 7 --json
```

- `list-revisions` の `revisions` は新しい順。更新時刻 (`updated_at`、JST)、更新者 (`updated_by`)、変更メッセージ (`revision_message`) で候補を絞り、記事番号と `--per-page` を固定して必要なら `next_page` を `--page` に渡す。トップレベルの `revision_number` は最初に取得した記事の最新版なので、過去の版番号は計算せず一覧から選ぶ
- `get-revision` の `revision_number` は指定した版を示す。当時の `title`、`tags`、日別記事全体の `body`、esaが返した `diff` を確認できる。どちらも読み取り専用で、過去の版に戻すコマンドはない
- 同じ日付の同じカテゴリに属する版だけを取得できる。`omitted_count` はそのページから除外された件数。`diff_omitted: true` は直前の版が同じカテゴリであることを確認できず差分を省略した印なので、変更がなかったと判断しない

## 記事のタグ管理

タグは日別記事全体に付く。変更前に `list-allowed-tags` の `allowed_tags` で名前と説明を確認する。許可されていないタグを追加・削除するために、自分で許可リストを書き換えない。曜日タグは自動管理される。

```bash
esa-scratchpad list-allowed-tags --json

# list や get の post_number を使い、現在の tags を確認
esa-scratchpad list-tags --post-number 12345 --json

# 依頼された操作だけを実行
esa-scratchpad add-tag -p 12345 --tag 卓球 --json
esa-scratchpad remove-tag -p 12345 --tag 卓球 --json
```

タグの変更もメモの書き込みと同じマシン・状態ディレクトリのCLIで実行する。別端末やブラウザでの同時編集ではタグが失われることがある。成功時も標準エラー出力を確認し、リビジョン番号が飛んだ警告が出たら自動再送しない。同じ記事番号で `list-revisions` を使って更新前後の版を特定し、`get-revision` で各版の `tags` を取得して `list-tags` の現在のタグと比較する。

結果の `tags` と `changed` を確認する。既に付いているタグの追加は `changed: false` で成功する。付いていないタグの削除や存在しない記事への変更はエラーになる。

## 連続投稿・エラー時の扱い

- 同一マシンで書き込むCLIは同じ状態ディレクトリを使う。既定は `~/.local/state/esa-scratchpad/`。絶対パスの `XDG_STATE_HOME` を指定した場合はその直下の `esa-scratchpad/` を使う
- `scratchpad.lock` と `posts.json` は削除・置換しない。ロックはプロセス終了時に解放される
- 標準エラー出力のJSONが `error: "lock_timeout"` かつ `retryable: true` のときだけ、対象日を変えずに数秒後に再試行する。繰り返し回数には上限を設ける
- 作成結果が不明な場合は、記事とメモの有無を確認する。作成済みの警告が出たら再送しない

## 投稿・編集後の確認と報告

`add` や `edit` が成功したら、結果の `post_number` と `timestamp_id` を使って必ず `get` で本文を確認する。IDが重複すると `add` は別のIDを割り当てるため、次の例の値は実際の戻り値に置き換える。

```bash
esa-scratchpad get --post-number 12345 --timestamp 185700000000 --json
```

- `--post-number` (`-p`) は `list`、`get`、`list-revisions`、`get-revision`、`list-tags`、`add-tag`、`remove-tag` で使える。`--date` とは併用しない。検索を経由しないので投稿直後も確認できる。現在の記事のカテゴリは `<カテゴリプレフィックス>/YYYY/MM/DD` に限られるため、投稿時に `--category-prefix` を変更した場合は同じ値を指定する
- 成功時の `revision_number` は記事全体のリビジョン番号。ユーザーには `add`、`edit`、`get` の `entry_url` または `list` の対象メモの `entry_url` をパーマリンクとして報告する。`delete` と `rename` には `entry_url` がないため、記事へのリンクは `post_url` を使う
