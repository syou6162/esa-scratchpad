# esa-scratchpad

[esa.io](https://esa.io) のラクガキ帳（日報スクラッチパッド）を操作する CLI ツール。

日付ごとの記事でメモを一覧表示・取得・追加・編集・削除できます。各メモのパーマリンクの取得や、記事のタイトル変更・タグ管理にも対応しています。

## インストール

Go 1.26 以上で `main` のCLIをインストールします。

```bash
go install github.com/syou6162/esa-scratchpad/cmd/esa-scratchpad@main
esa-scratchpad --help
```

インストール先は `go env GOBIN` で確認できます。空の場合は通常 `$(go env GOPATH)/bin` です。このディレクトリを `PATH` に追加してください。

以前のバイナリがある場合は、`command -v esa-scratchpad` で実行されるファイルを確認し、新しいインストール先を `PATH` で優先してください。環境変数と既存の記事はそのまま使えます。

### 環境変数

`list-allowed-tags` は `ESA_SCRATCHPAD_ALLOWED_TAGS` だけを参照します。以下の必須項目はesaの記事を扱うコマンドに必要です。

| 変数名 | 必須 | 説明 |
|--------|------|------|
| `ESA_SCRATCHPAD_ACCESS_TOKEN` | Yes | esa.io API アクセストークン (`list`、`get`、`list-tags` はread権限、書き込みにはwrite権限も必要) |
| `ESA_TEAM_NAME` | Yes | esa.io チーム名 |
| `ESA_CATEGORY_PREFIX` | Yes | カテゴリプレフィックス（例: `日報/ラクガキ帳`） |
| `ESA_POST_NAME` | No | 投稿名（デフォルト: `ラクガキ帳`） |
| `ESA_SCRATCHPAD_ALLOWED_TAGS` | No | 記事に追加・削除できるタグのJSON配列。未設定または `[]` ではタグ変更を許可しません |

## 使い方

### list / get — メモを探して本文を取得

```bash
# 今日 (JST) のメモを新しい順に表示
esa-scratchpad list

# 指定日の一覧から12桁の timestamp_id を選び、同じ日の本文を取得
esa-scratchpad list --date 2026-05-18 --json
esa-scratchpad get --date 2026-05-18 --timestamp 153000123456 --json

# 記事番号が分かる場合は検索を省略
esa-scratchpad list --post-number 12345
esa-scratchpad get -p 12345 -t 153000123456
```

`list` のJSONには `entries` 配列が入ります。各メモには時刻 (`display_time`)、12桁のID (`timestamp_id`、`HHMMSSffffff`)、空行を除いた最初の行 (`first_line`、前後の空白を除く)、パーマリンク (`entry_url`) が含まれます。`get` は `--timestamp` (`-t`) が必須で、`first_line` の代わりに画像を含むMarkdown本文全体を `text` で返します。時刻アンカーは本文に含みません。通常表示では改行・タブを除く制御文字と双方向テキストの制御文字を `�` に置き換えます。本文をそのまま取得するには `--json` を使ってください。

記事にメモがない場合は `entries: []`、メモの本文が空の場合は `text: ""` です。記事や指定したIDが見つからない場合はエラーになります。

- 日付指定では保存済みの記事番号を優先し、番号がない場合は日別カテゴリを検索します。本文は記事番号で取り直します。
- `--post-number` (`-p`、10進の正の整数) は `--date` と併用できません。記事番号を指定すると検索や保存済みの記事番号を使わず、カテゴリが `<カテゴリプレフィックス>/YYYY/MM/DD` に一致する記事だけを読み取ります。
- どちらのコマンドも書き込みロックを取得せず、記事やローカルの状態ファイルを変更しません。

### add — エントリを投稿

```bash
# テキストを直接指定
esa-scratchpad add --text "今日のメモ"

# ファイルから読み込み
esa-scratchpad add --text-file memo.txt

# オプション指定
esa-scratchpad add --text "メモ" \
  --date 2026-05-18 \
  --timestamp 153000000000 \
  --category-prefix "日報/テスト" \
  --json
```

### edit — エントリを修正

```bash
esa-scratchpad edit --timestamp 153000123456 --text "修正テキスト"
```

### delete — エントリを削除

```bash
esa-scratchpad delete --timestamp 153000123456
```

### rename — タイトルを変更

```bash
esa-scratchpad rename --name "新しいタイトル"
```

### 記事のタグを管理

タグは日別記事全体に付きます。変更を許可するタグ名と任意の説明を環境変数に設定します。

```bash
export ESA_SCRATCHPAD_ALLOWED_TAGS='[{"name":"卓球","description":"練習や観戦の記録"},{"name":"読書"}]'
esa-scratchpad list-allowed-tags --json
esa-scratchpad list-tags --date 2026-05-18 --json

# 一覧で確認した記事番号を指定
esa-scratchpad add-tag --post-number 12345 --tag 卓球 --json
esa-scratchpad remove-tag -p 12345 --tag 卓球 --json
```

- `list-allowed-tags` は通信や状態ファイルの参照をせず、設定を `allowed_tags` 配列で返します。不正なJSON、空の名前、名前の重複、名前や説明の前後の空白・制御文字はエラーです。自動で付く曜日タグ (日曜日〜土曜日) は許可リストに登録できません。
- `list-tags` は `list` と同じ手順で記事を読み、許可リスト外のタグも含めて表示します。許可リストの設定に誤りがあっても使えます。
- `add-tag` と `remove-tag` は書き込みロックを取得してから最新の記事を読み、許可されたタグを1つ追加・削除します。送信するのはタグ一覧と変更メッセージだけです。本文とタイトルを維持し、記事がなければ作成せずエラーになります。
- 記事のタグを扱う3コマンドは `--json` で操作後の `tags` 配列 (0件なら `[]`) を返します。追加・削除では更新の有無を `changed` で示します。既存タグの追加は更新を送らず `changed: false` で成功し、付いていないタグの削除はエラーになります。

#### 複数のエージェントがタグを変更するとき

同じ記事に書き込むエージェントは、同じマシンの同じ状態ディレクトリを使うCLIに書き込みを集約してください。メモの追加・編集・削除でもタグを送信するため、これらの操作も同じロックで直列化します。

[esaの記事更新API](https://docs.esa.io/posts/102) にはタグ配列全体を送ります。別端末やブラウザからの編集はロックの対象外で、同時にタグを変更すると片方が失われることがあります。タグ更新の前後でリビジョン番号が2以上進むと、CLIは成功を返しつつ標準エラー出力で警告します。警告が出たら再送せず、esaの編集履歴と現在のタグを確認してください。すべての競合を検出できるわけではありません。

### 共通オプション

`list-allowed-tags` が受け付ける出力オプションは `--json` だけです。記事を扱うコマンドでは次のオプションを使えます。

| フラグ | 短縮 | 説明 | デフォルト |
|--------|------|------|-----------|
| `--date` | `-d` | 対象日付（YYYY-MM-DD） | 今日（JST） |
| `--post-number` | `-p` | `list`、`get`、`list-tags`、`add-tag`、`remove-tag` で日付の代わりに指定する記事番号 | なし |
| `--category-prefix` | `-c` | カテゴリプレフィックス | 環境変数 `ESA_CATEGORY_PREFIX` |
| `--json` | | JSON 形式で出力 | false |

### テキスト入力

`--text` または `--text-file` のどちらかでテキストを指定します。同時指定はエラーになります。画像を添付するときはテキストを省略できます。

### 画像添付

`add` と `edit` で `--image` にローカル画像のパスを指定します。複数回指定すると、指定順に画像をアップロードし、本文の末尾に1行ずつMarkdownで埋め込みます。

```bash
# メモに2枚添付する
esa-scratchpad add --text "観戦メモ" --image "第1試合.png" --image "第2試合.jpg" --json

# 画像だけで新しいメモを作る
esa-scratchpad add --image ./photo.webp

# 指定したメモの本文と既存画像を残して追記する
esa-scratchpad edit -t 153000123456 --image ./photo.png

# テキストを指定すると、メモ全体を新しい本文と画像で置き換える
esa-scratchpad edit -t 153000123456 --text-file memo.md --image ./photo.png
```

- PNG、JPEG、GIF、WebPに対応しています。拡張子とヘッダーを確認します。1ファイルの上限は50 MiBで、esa側の設定によってはさらに小さい制限があります。
- 全ファイルを一時ディレクトリにコピーして確認し、対象のメモを特定してから送信します。処理中は画像の合計サイズ分の空き容量が必要です。
- 画像の送信に失敗した場合や、送信後の再確認で他の更新を検知した場合は、記事を書き込みません。途中で失敗した場合、送信済みの画像は自動削除されません。

### 出力

`add` の出力例です。

```
✓ エントリを投稿しました
  投稿: https://yasuhisa.esa.io/posts/12345
  タイムスタンプ: 15:30
  メモ: https://yasuhisa.esa.io/posts/12345#153000123456
```

`--json` では成功時に `success` と `action` を返します。`list-allowed-tags` を除く各コマンドは記事番号 (`post_number`)、記事URL (`post_url`)、リビジョン番号 (`revision_number`) も返します。`add`、`edit`、`get` はメモの `entry_url` も返します。`delete` と `rename` にはメモのリンクは付きません。esaから記事URLが返らなかった場合、`entry_url` は空文字列になります。

```json
{
  "success": true,
  "post_url": "https://yasuhisa.esa.io/posts/12345",
  "post_number": 12345,
  "revision_number": 3,
  "timestamp_id": "153000123456",
  "entry_url": "https://yasuhisa.esa.io/posts/12345#153000123456",
  "action": "add"
}
```

`add` で指定したIDが既存のメモと重なると、別のIDが割り当てられます。投稿・編集直後の確認には、結果の `post_number` と `timestamp_id` を使ってください。検索への反映を待たずに取得できます。

```bash
esa-scratchpad get --post-number 12345 --timestamp 153000123456 --json
```

### エージェントから連続で書き込むとき

同じマシンで複数のCLIを使う場合は、同じローカルの状態ディレクトリを使ってください。既定は `~/.local/state/esa-scratchpad/` です。`XDG_STATE_HOME` に絶対パスを設定すると、その直下の `esa-scratchpad/` を使います。

ロックにはmacOS、Linux、FreeBSD、OpenBSD、NetBSD、DragonFly BSD、Solaris、illumosで `flock` を、Windowsで `LockFileEx` を使います。AIXやPlan 9などロック未対応の環境では、書き込み前にエラーで終了します。

- `scratchpad.lock` で、日付やチームを問わず全コマンドの書き込みを1件ずつ実行します。ロックは記事の検索前から、画像送信・記事の保存・記事番号の記録が終わるまで保持します。プロセス終了時に解放されます。ファイルは残るので、削除や置換はしないでください。
- `posts.json` にチームと日付を含むカテゴリごとの記事番号を記録します。本文、画像、トークンは保存しません。更新時は同じディレクトリの一時ファイルを使って置き換えます。
- 日付検索で既存記事が見つかったときも、本文とタグは番号で取り直します。メモやタイトルの書き込みで保存した記事番号があれば、次回からは直接取得し、カテゴリの一致を確認します。検索で複数の記事が見つかった場合は停止します。番号が有効な間は再検索しないため、他のクライアントが後から作った重複記事は検出できません。

ロックを10秒以内に取得できなかった場合、esaへの送信はなく、終了コードは1です。`--json` では標準エラー出力に次の内容が返ります。

```json
{
  "success": false,
  "action": "add",
  "error": "lock_timeout",
  "message": "別の処理が実行中です。数秒後に再試行してください。",
  "retryable": true
}
```

自動再試行はこのエラーに限り、回数に上限を設けてください。日付をまたぐ可能性があれば最初から `--date` を指定します。

#### 作成結果が不明な場合

新規作成前に `posts.json` に保留期限を記録します。強制終了や通信障害で結果が不明なときは、検索結果が0件でも送信開始から2分間は再作成を止めます。記事が検索で見つかればその時点で番号を取得できます。作成が明示的に拒否された場合 (HTTP 400、401、403、404、422、429) は保留を解除します。作成後に番号の保存だけが失敗した場合は成功を返し、標準エラー出力で警告します。

再送前にesaで記事とメモの両方を確認してください。別のマシンや状態ディレクトリからの操作、保留期限を超える検索遅延、同じメモの再送による重複は防げません。

保存した記事が削除・移動され、対象カテゴリに別の記事を確認できない場合は自動作成を止めます。元の記事を戻すか、既存記事がないことを確認して対象カテゴリに空の記事を1つ用意してください。次の実行時に番号を再確認します。

## 開発

リポジトリのルートで実行します。テストではesaへの通信や投稿は行いません。

```bash
go build ./cmd/esa-scratchpad
./esa-scratchpad --help
go vet ./...
go test ./...
```

[テスト手順](cmd/esa-scratchpad/TESTING.md) にCIと同じ検証、プロパティベースドテスト、ミューテーションテストの実行方法をまとめています。

## ライセンス

MIT
