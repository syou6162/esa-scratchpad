# esa-scratchpad

[esa.io](https://esa.io) のラクガキ帳（日報スクラッチパッド）を操作する CLI ツール。

日付ごとの記事でメモを一覧表示・取得・追加・編集・削除できます。定期的に書き直すメモは `upsert` で同じパーマリンクのまま更新できます。記事の全文取得・タイトル変更・タグ管理・編集履歴の確認・過去の版への復元にも対応しています。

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
| `ESA_SCRATCHPAD_ACCESS_TOKEN` | Yes | esa.io API アクセストークン (記事や編集履歴の取得にはread権限、書き込みにはwrite権限も必要) |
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

### get-post — 日別記事の最新版を全文取得

```bash
# 日付を省略すると今日 (JST) の記事
esa-scratchpad get-post --json
esa-scratchpad get-post -d 2026-05-18 --json
esa-scratchpad get-post -p 12345 --json
```

`get-post` は `list` と同じ方法で記事を特定します。本文を個々のメモに分けずに読むため、時刻アンカーのない行も取得できます。書き込みロックは取得せず、記事や状態ファイルを変更しません。

`--json` の `body` は時刻アンカーを含むMarkdown全文です。`success`、`action` (`get-post`)、`post_number`、`post_url`、`revision_number` と、その版の `title`、`category`、`tags`、`wip` も返します。

### add — エントリを投稿

日付を指定した場合や、日付も記事番号も省略した場合 (JSTの今日) は、日別記事がなければ作成します。既存の記事にだけ追記したいときは、`--post-number` (`-p`) を使います。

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

#### 作成直後に別の端末から追記する

最初の端末の `add --json` が返した `post_number` と `revision_number` を、同じチームとカテゴリプレフィックスを使う別端末のエージェントに渡します。たとえば記事番号が12345、版が1なら、検索への反映を待たずに追記できます。

```bash
esa-scratchpad add -p 12345 --expected-revision 1 --text "追加の調査結果" \
  --change-reason "調査の続きを同じ記事に記録するため" --json
```

`add` と `upsert` で `-p` を指定すると、書き込みロックを取ってから指定の記事を直接取得します。記事が存在しない場合や、カテゴリが `<カテゴリプレフィックス>/YYYY/MM/DD` に一致しない場合は停止します。検索、新規作成、`posts.json` の読み書き、曜日を含むタグの変更は行いません。`--date` (`-d`) とは併用できません。

`-p` と併用する `--expected-revision` は任意です。版が違えば、画像送信や `upsert` の変更有無の判定より前に止まります。版番号だけを差し替えて再送せず、`get-post -p 12345 --json` で内容を確認し直してください。

### upsert — 同じ日の定期メモを作成・更新

日中に何度も集計し直すメモには、その記事内で一意の識別行を決めます。次の例では、集計値が変わっても `記録ID: daily-report` の行を変えずに実行します。

```bash
esa-scratchpad upsert -d 2026-05-18 --match-line '記録ID: daily-report' \
  --text '本日の集計
注文数は42件
記録ID: daily-report' \
  --change-reason "最新の注文数を反映するため" --json
```

`--match-line` は必須です。空文字列、前後の空白、改行は使えません。`--text` または `--text-file` の本文にも同じ行をちょうど1回含めてください。CLIは識別行を自動で追加しません。入力本文の前後の空白を取り除き、改行 (CRLF・CR) をLFに揃えます。識別行は大文字・小文字を区別し、行全体が完全に一致するときにだけ対象にします。部分一致や正規表現は使いません。

| 対象記事内の一致行 | 動作 | JSONの `operation` |
|---|---|---|
| 0件 | メモを追加。`-p` を省略した場合のみ、記事がなければ新規作成 | `created` |
| 1件、本文が異なる | そのメモのIDとパーマリンクを保ち、本文全体を置換 | `updated` |
| 1件、本文が同じ | 取得のみで、記事の版を増やさない | `unchanged` |
| 2件以上 | 同じメモ内での重複も含め、書き込まずエラー | — |

更新時は画像のMarkdownや手で追記した内容も置き換わるため、残したい内容をすべて本文に含めてください。`--image` は使えません。`--timestamp` (`-t`) は新しくメモを追加する場合だけ使うID候補です。

再実行時は記事番号または日付、カテゴリプレフィックス、識別行を固定してください。記事番号が分かれば、上の例の `-d 2026-05-18` を `-p 12345` に置き換えられます。成功時のJSONには `action: "upsert"` と上記の `operation`、対象メモの `timestamp_id` と `entry_url` が入ります。

### edit — エントリを修正

`edit` と `delete` はどちらも12桁の `--timestamp` (`-t`) が必須です。日付が分かる場合は `--date` (省略時はJSTの今日)、記事番号が分かる場合は `--post-number` (`-p`) で記事を指定します。両方は指定できません。

```bash
# list の post_number と対象の timestamp_id で本文を確認
esa-scratchpad list -d 2026-05-18 --json
esa-scratchpad get -p 12345 -t 153000123456 --json

# get で確認した revision_number が 9 の場合
esa-scratchpad edit -p 12345 -t 153000123456 --expected-revision 9 \
  --text "開始は15時半" --change-reason "主催者から開始時刻の訂正が届いたため" --json
```

`-p` で編集・削除する場合は書き込みロックを取ってから指定の記事を直接取得し、日別カテゴリを確認します。検索や保存済みの記事番号は使わず、記事の新規作成もしません。変更するのは記事本文と変更メッセージだけです。曜日タグがない場合も追加しません。

`-p` と併用する `--expected-revision` は任意です。指定した版と異なる場合は画像の送信や記事の更新を始める前に止まります。別のメモの変更でも記事の版は進むため、番号だけを差し替えず、同じ記事番号とIDで `get` をやり直してください。

### delete — エントリを削除

```bash
# 削除対象の本文を確認し、取得した版が 12 ならその版を指定
esa-scratchpad get -p 12345 -t 185700000000 --json
esa-scratchpad delete -p 12345 -t 185700000000 --expected-revision 12 \
  --change-reason "同じメモを二重に投稿したため" --json
```

最後のメモを削除しても記事は残ります。

### メモの書き込みと同時編集

`add`、`upsert`、`edit`、`delete` で既存記事の本文を更新するときは、日付や記事番号の指定にかかわらず[esaの3-wayマージ](https://docs.esa.io/posts/102#original_revisionについて) を使います。取得後に別端末から加わった変更を取り込めるよう、取得時のMarkdown全文・版番号・最終更新者 (`updated_by.screen_name`) を `post.original_revision` として送ります。

別のメモの編集まで競合しないよう、元のMarkdownのうち操作対象の範囲だけを書き換えます。ほかのメモの順序や改行は維持します。新しいメモは、そのメモより時刻が古いものが最初に現れる位置に差し込みます。古いメモがなければ末尾に追加します。`list` の表示は引き続き時刻の降順です。

版番号や最終更新者が取得できなければ、画像の送信や記事の更新前に中止します。記事の新規作成には変更前の版は不要です。`upsert` で本文が同じ場合は更新を送りません。

- esaが競合を返した場合 (`overlapped: true`) は終了コード1になります。競合を含む本文がすでに保存された可能性があります。
- `upsert` では、別端末が同じ識別行を別のメモに追加すると、本文のマージに成功しても識別行が重複することがあります。更新応答の本文で識別行が1件だけあり、そのメモのIDが今回の対象と一致することを確認できない場合も、終了コード1になります。保存済みの内容は自動で取り消しません。
- 更新に成功しても版が2以上進んだ場合は、標準エラー出力に警告が出ます。

競合や警告が出た場合、または更新結果が不明な場合は、再送せずに `get-post -p 12345` で現在の本文を、`list-revisions -p 12345` で履歴を確認してください。

### rename — タイトルを変更

```bash
esa-scratchpad rename --name "新しいタイトル"

# get-post で確認した記事番号と版を指定
esa-scratchpad rename -p 12345 --expected-revision 9 --name "朝の散歩、読書、卓球の練習" \
  --change-reason "一覧から一日の話題を振り返れるようにするため" --json
```

日付指定・記事番号指定のどちらでも、タイトルと変更メッセージだけを送ります。下書きのタイトルも変更でき、本文・タグ・公開状態 (WIP) は送信しません。

タイトルは漢字・ひらがな・カタカナ・半角英数字のいずれかで始めます。半角・全角スペース、改行、`/`、`.`、`。`、`!`、`！`、`?`、`？` は使えません。

### 変更理由を残す

`add`、`upsert`、`edit`、`delete`、`rename`、`rollback` では、`--change-reason` で変更の理由を指定できます。上の `edit` の例では、esaの編集履歴に `エントリ修正: 主催者から開始時刻の訂正が届いたため` と記録されます。メモの本文や記事のタイトルには入りません。

理由を省略すると従来どおり操作名だけを記録します。空文字列はエラーです。エージェントが操作するときは、毎回理由を一文で添えてください。前後の空白も含めてそのまま保存されるため、認証情報は含めないでください。タグの変更メッセージは自動生成されます。

### list-revisions / get-revision — 記事の編集履歴を確認

```bash
# 指定日の履歴を1ページ分取得
esa-scratchpad list-revisions --date 2026-05-18 --page 1 --per-page 20 --json

# 一覧で確認した記事番号とリビジョン番号で、その時点の内容を取得
esa-scratchpad get-revision --post-number 12345 --revision-number 7 --json
```

どちらもesaのベータ版リビジョンAPIを使います。現在の記事が `<カテゴリプレフィックス>/YYYY/MM/DD` にあることを確認します。読み取り専用で、書き込みロックを取得せず、記事や状態ファイルを変更しません。

- `list-revisions` の `revisions` は新しい順です。各項目は版番号 (`revision_number`)、更新時刻 (`updated_at`、JST)、更新者 (`updated_by`)、変更メッセージ (`revision_message`) を含み、本文は含みません。トップレベルの `revision_number` は最初に記事を取得した時点の最新版です。
- `--page` と `--per-page` (1〜100件) は一覧専用です。記事番号と `--per-page` は変えず、JSONの `next_page` や `prev_page` の番号を `--page` に指定して移動します。`page`、`per_page`、`total_count` は値が分かる場合に表示します。
- `get-revision` は `--revision-number` (`-r`) が必須です。取得する版は一覧にある番号から選びます。JSONの `revision_number` は指定した版を示し、一覧の各項目の情報に加えて、当時の `title`、`tags`、日別記事全体のMarkdown (`body`)、esaが返した差分 (`diff`、HTML) を確認できます。

現在の記事とカテゴリが異なる版やカテゴリが不明な版は取得できません。一覧ではそのページで除外した件数を `omitted_count` に示します。`total_count` は除外前の総件数です。表示が0件でも `next_page` があれば続きがあります。

差分には直前の版から削除された行も含まれます。差分がある場合は直前の版も取得し、同じカテゴリか確認します。初版、直前の版が見つからない場合、カテゴリが一致しない場合は、指定した版の本文を返し、`diff` を空文字列にして `diff_omitted: true` を付けます。

### rollback — 日別記事全体を過去の版に戻す

esaの復元APIで、指定した版のタイトル・タグ・本文を新しい版として保存します。下書き・公開状態 (WIP) は復元直前の状態を維持します。過去の履歴は残りますが、復元先より後に追加したメモやほかの人の編集も現在の記事から消えます。

まず `list-revisions` で記事番号と最新版を確認し、`get-revision` で復元先とそれ以降の変更を確認してください。例では記事 #12345 の最新版が第9版で、第7版の内容に戻します。

```bash
esa-scratchpad list-revisions -p 12345 --json
esa-scratchpad get-revision -p 12345 -r 7 --json
esa-scratchpad get-revision -p 12345 -r 8 --json
esa-scratchpad get-revision -p 12345 -r 9 --json
```

消える変更を確認してから実行します。記事番号 (`--post-number`)、復元先 (`--revision-number`)、確認した最新版 (`--expected-revision`) はすべて必須で、正の整数を指定します。`--expected-revision` には一覧のトップレベルの `revision_number` を使います。`--date` は使えません。

```bash
esa-scratchpad rollback -p 12345 -r 7 --expected-revision 9 \
  --change-reason "誤って上書きした記事全体を復元するため" --json
```

- 現在の記事と復元先の日別カテゴリは完全に一致する必要があります。復元で追加・削除されるタグは `ESA_SCRATCHPAD_ALLOWED_TAGS` による許可が必要です。曜日タグは変更できません。両方の版にあるタグは許可リストに含める必要がありません。
- ほかの書き込みと同じロックを取り、復元直前に最新版を再確認します。`--expected-revision` と異なる場合は書き込まずに止まります。番号だけを差し替えず、履歴を確認し直してください。
- 最後の確認から復元までの間に、ブラウザや別端末からの更新が入る可能性は残ります。競合の警告が出た場合や、復元リクエストの失敗・タイムアウトで結果が不明な場合は、再送せずに履歴を確認してください。`-c` でカテゴリプレフィックスを指定した場合は、履歴の確認にも同じ値を使います。

成功時のJSONには記事番号 (`post_number`) とURL (`post_url`) に加え、復元先 (`restored_from_revision_number`)、復元直前に確認した版 (`previous_revision_number`)、復元後の新しい版 (`revision_number`) が入ります。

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

同じ記事に書き込むエージェントは、同じマシンの同じ状態ディレクトリを使うCLIに書き込みを集約してください。メモの書き込みも同じロックで直列化します。

新しい記事には対象日の曜日タグが付きます。記事番号を指定せずに既存記事の本文を更新するときは、取得したタグ配列に曜日タグがない場合だけ、曜日を追加してタグを送信します。タグ配列が欠落または `null` の場合や、`-p` でメモを追加・編集・削除する場合はタグを送信しません。

本文の3-wayマージはタグには適用されません。曜日の補完や `add-tag`・`remove-tag` では、[esaの記事更新API](https://docs.esa.io/posts/102) にタグ配列全体を送るため、別端末やブラウザで同時に変更したタグが失われることがあります。タグ更新の前後でリビジョン番号が2以上進むと、CLIは成功を返しつつ標準エラー出力で警告します。すべての競合を検出できるわけではありません。

警告が出たら再送せず、同じ記事番号で `list-revisions` を実行してください。更新前後の版を `get-revision` で取得し、それぞれの `tags` と `list-tags` の現在のタグを見比べます。

### 本文を確認してからタイトルやタグを変更するとき

`rename`、`add-tag`、`remove-tag` は、記事番号を指定したときだけ任意で `--expected-revision` を使えます。`get-post --json` の `post_number` と `revision_number` をそれぞれ `-p` と `--expected-revision` に渡すと、書き込みロックの取得後に版を照合し、一致しなければ変更を中止します。版を指定したタグ更新は、取得した記事にタグ一覧がない場合も中止します (空配列なら更新可能)。最後の照合から更新までの間に別端末やブラウザで行われる編集との競合は防げません。

エージェントは依頼されたときだけ次の操作を行います。通常のメモ投稿に伴うタイトル生成やタグ同期は行いません。競合の警告が出た場合や更新結果を確認できない場合は、再送せず `list-revisions` で編集履歴を確認してください。

- タイトル生成では `get-post` の全文から主な話題を3〜5件ほど選び、朝から順に読点でつないで `rename` します。
- タグ同期では `list-allowed-tags` で許可された名前と説明を確認してから `get-post` で全文を読み、許可されたタグだけを対象に過不足を1件ずつ修正します。

本文が空の場合や差分がない場合は更新しません。複数の変更を行うときは1操作ごとに `get-post -p` で読み直し、残りの変更が必要か確認してから新しい版を使います。版が一致しなかった場合も、番号だけを差し替えて再送せず、最新の内容を確認してください。

### 共通オプション

`list-allowed-tags` が受け付ける出力オプションは `--json` だけです。記事を扱うコマンドでは次のオプションを使えます。

| フラグ | 短縮 | 説明 | デフォルト |
|--------|------|------|-----------|
| `--date` | `-d` | 対象日付 (YYYY-MM-DD、`rollback` では使用不可) | 今日 (JST) |
| `--post-number` | `-p` | 日付の代わりに指定する記事番号 (正の整数)。`rollback` では必須 | なし |
| `--expected-revision` | | 確認した最新版の番号 (正の整数)。`add`、`upsert`、`edit`、`delete`、`rename`、`add-tag`、`remove-tag` では `-p` と併用する場合のみ任意。`rollback` では必須 | なし |
| `--category-prefix` | `-c` | カテゴリプレフィックス | 環境変数 `ESA_CATEGORY_PREFIX` |
| `--json` | | JSON 形式で出力 | false |

### テキスト入力

`--text` または `--text-file` のどちらかでテキストを指定します。同時指定はエラーになります。`add` と `edit` で画像を添付するときはテキストを省略できます。

### 画像添付

`add` と `edit` で `--image` にローカル画像のパスを指定します。複数回指定すると、指定順に画像をアップロードし、本文の末尾に1行ずつMarkdownで埋め込みます。

```bash
# メモに2枚添付する
esa-scratchpad add --text "観戦メモ" --image "第1試合.png" --image "第2試合.jpg" --json

# 画像だけで新しいメモを作る
esa-scratchpad add --image ./photo.webp

# get で確認した記事番号・ID・版を指定し、本文と既存画像を残して追記する
esa-scratchpad edit -p 12345 -t 153000123456 --expected-revision 9 --image ./photo.png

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

`--json` では成功時に `success` と `action` を返します。`list-allowed-tags` を除く各コマンドは記事番号 (`post_number`)、記事URL (`post_url`)、リビジョン番号 (`revision_number`) も返します。`add`、`upsert`、`edit`、`get` はメモの `entry_url` も返します。`delete` と `rename` にはメモのリンクは付きません。esaから記事URLが返らなかった場合、`entry_url` は空文字列になります。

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

`add` や `upsert` で新しくメモを追加する際、指定したIDが既存のメモと重なると、別のIDが割り当てられます。投稿・編集直後の確認には、結果の `post_number` と `timestamp_id` を使ってください。検索への反映を待たずに取得できます。

```bash
esa-scratchpad get --post-number 12345 --timestamp 153000123456 --json
```

### エージェントから連続で書き込むとき

同じマシンで複数のCLIを使う場合は、同じローカルの状態ディレクトリを使ってください。既定は `~/.local/state/esa-scratchpad/` です。`XDG_STATE_HOME` に絶対パスを設定すると、その直下の `esa-scratchpad/` を使います。

macOS、Linux、FreeBSD、OpenBSD、NetBSD、DragonFly BSD、Solaris、illumosでは `flock` で書き込みを直列化します。ロック未対応の環境では、書き込み前にエラーで終了します。

- `scratchpad.lock` で、日付やチームを問わず全コマンドの書き込みを1件ずつ実行します。ロックは記事の検索前から、画像送信・記事の保存・記事番号の記録が終わるまで保持します。プロセス終了時に解放されます。ファイルは残るので、削除や置換はしないでください。
- `posts.json` にチームと日付を含むカテゴリごとの記事番号を記録します。本文、画像、トークンは保存しません。更新時は同じディレクトリの一時ファイルを使って置き換えます。
- 日付検索で既存記事が見つかったときも、本文とタグは番号で取り直します。検索で複数の記事が見つかった場合は停止します。保存済みの番号があれば直接取得し、カテゴリの一致を確認します。その番号が有効な間は再検索しないため、他のクライアントが後から作った重複記事は検出できません。記事番号指定 (`-p`) の場合は保存済みの番号を参照・更新しません。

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

自動再試行はこのエラーに限り、回数に上限を設けてください。記事番号や確認した版は変えず、日付で指定する場合は日付をまたいでも対象が変わらないよう最初から `--date` を指定します。

#### 作成結果が不明な場合

新規作成前に `posts.json` に保留期限を記録します。強制終了や通信障害で結果が不明なときは、検索結果が0件でも送信開始から2分間は再作成を止めます。記事が検索で見つかればその時点で番号を取得できます。作成が明示的に拒否された場合 (HTTP 400、401、403、404、422、429) は保留を解除します。作成後に番号の保存だけが失敗した場合は成功を返し、標準エラー出力で警告します。

再送前にesaで記事とメモの両方を確認してください。別のマシンや状態ディレクトリからの操作、保留期限を超える検索遅延、`add` で同じメモを再送した場合の重複は防げません。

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
