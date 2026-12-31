# CLIのテスト

リポジトリのルートから実行します。HTTPリクエストはメモリ内で受け、状態ファイルにはテストごとの一時ディレクトリを使います。esaのトークンやテスト用チームは不要です。

```sh
go test ./...
```

## CI

[Go checks](../../.github/workflows/go.yml) は、Goソース、テストデータ、ルートの `go.*`、ワークフロー自身に変更があるPRと `main` へのpushで実行します。Linuxでは書式、モジュール、静的解析、ビルド、レース検出付きのテストを実行します。手元でLinuxと同じ検証をする場合は、次の順で実行します。`gofmt -l` の出力は空であることを確認してください。

```sh
gofmt -l .
go mod tidy -diff
go vet ./...
go build ./...
go test -count=1 -race -shuffle=on -cover ./...
```

## 同時書き込みと検索の反映遅延

`TestConcurrentAddProcesses` はテストバイナリをもう1プロセス起動し、先行プロセスへの作成応答をパイプで止めます。後続がロック解放を待ち、検索が0件のままでも記事番号で追記して、同一時刻のメモを両方残すことを確認します。`TestCreateProcessKilled` は同じタイミングで先行プロセスを強制終了し、二重作成の防止と検索反映後の復旧を検証します。

`TestAddByNumberWhileSearchLags` は記事作成後に状態ディレクトリを切り替え、検索に反映される前に別端末から記事番号で追記するケースを再現します。`TestEntryUpdateNoCreateByNumber` は `add` と `upsert` で記事がない場合やカテゴリが違う場合に、直接取得だけで終了することを確認します。

```sh
go test -race -count=10 -run 'Test(ConcurrentAddProcesses|ConcurrentAddTagProcesses|CreateProcessKilled|AddWhileSearchLags|AddByNumberWhileSearchLags|LockTimeoutBeforeRequests)$' ./cmd/esa-scratchpad
```

`TestPostIndexReplacementWhileReading` は読み手が `posts.json` を開いたまま別の記事番号で置換します。開いていた読み手は旧版を、新たな読み手は新版を読めることを確認します。

## 識別行を使った定期メモの作成・更新

`TestUpsertLifecycle` は作成・更新・再送時のID、リンク、変更メッセージとリクエストを検証します。`TestConcurrentUpsertProcesses` は、先行プロセスが作成した記事がまだ検索に出ない状態で後続が同じ識別行を指定し、更新するか、同じ本文なら取得だけで終わることを確認します。

```sh
go test -race -run 'Test(Upsert|ConcurrentUpsert|LockTimeoutBeforeRequests)' ./cmd/esa-scratchpad
```

## 一覧・本文とパーマリンク

`TestReadAfterAddAtJSTMidnight` はJSTの午前0時に2件を同時刻で追加し、検索反映前でも採番されたIDで2件目を取得できることを検証します。`TestReadDayWhileWriterHoldsLock` は書き込み中でも状態ファイルを変更せずに読み取れること、`TestReadRejectsUnverifiedTarget` は対象外のカテゴリや不正な記事の本文を出力しないことを確認します。

```sh
go test -race -run 'Test(Read|Permalink|ListGet)' ./cmd/esa-scratchpad
```

## メモの更新と同時編集

`TestEntryUpdateByNumber` は `posts.json` が壊れた場合と、同じ日付に別の記事番号が記録された場合を扱います。記事番号指定の `edit`、`delete`、`add`、`upsert` の各操作で、指定した記事の本文が期待どおりに変わり、タグとファイルの内容は変わらないことを検証します。`TestEntryUpdateRejectsTarget` は記事やIDが見つからない場合、カテゴリが違う場合、IDが重複する場合の書き込みを検出します。

`TestImageAddByPostNumber` と `TestImageEditByPostNumber` は版が違うときは画像を送らず、画像送信後に記事を再取得することを確認します。`TestMixedVideoImageEditByNumber` は動画・画像の混在時にも版照合、指定順、既存本文への追記・置換、他のメモとタグの保持を検証します。`TestVideoUploadFormats` は5形式のMIME、無変換での送信、保存後のgetによるプレーヤーとリンクの取得を検証し、`TestVideoURLEscaping` はHTML属性とMarkdownのURLエスケープを別々に確認します。`TestVideoUsageErrors`、`TestVideoInputErrors`、`TestVideoFailureDoesNotWrite` は入力不備・送信失敗・競合時に記事を書き込まないことを検証します。`TestRequestDeadlines` は仮想時計で90秒の通信を再現し、記事・ポリシーAPIは60秒、ストレージ送信は5分の期限が適用され、応答本文の読み取りまで期限が維持されることを確認します。`TestResponseCloseCancelsRequest` は応答を閉じたときの期限の解放を確認します。`TestEntryUpdateLostResponse` では更新後の応答が失われても再送せず、編集履歴の確認を促すことを検証します。

```sh
go test -race -run 'Test(DailyUpdate|EntryUpdate|Image(Add|Edit)ByPostNumber|ImageFailureDoesNotWrite|UpsertUnchanged|UpsertMergedTarget|ConcurrentPostUpdatesAfterTag|LockTimeoutBeforeRequests)' ./cmd/esa-scratchpad
```

`TestEntryUpdateConcurrentMerge` は、15時・18時・12時の順に並んだCRLFの記事で、別端末が15時のメモを変更し、CLIが12時のメモを修正・削除するか19時のメモを追加するケースを再現します。日付指定の `add`、`edit`、`delete`、`upsert` (追加と更新)、記事番号指定の `add`、`upsert`、`delete` で、元の全文・版・更新者と、対象外の順序や改行を保った更新本文を検証します。テスト用のesa APIが競合 (`overlapped: true`) を返したときは、再送せず履歴の確認を促します。

`TestDailyUpdateMergeBase` は検索結果が古くても番号で再取得したMarkdown全文・版番号・最終更新者を `original_revision` に使うことを確認します。`TestDailyUpdatePreservesTags` は曜日タグの有無・空配列・nullにかかわらず、既存記事のadd/edit/delete/upsertでタグを送らないことを検証します。`TestEntryUpdateConcurrentMerge` は別端末の本文とタグの変更が同時に行われても両方保持することを確認します。

`TestUpsertMergedTarget` はマージ後の識別行が重複・移動・消失した場合や、本文を解析できない場合に、成功を返さず再送もしないことを確認します。

## 日別記事の全文取得と版を指定した更新

`TestGetPostFreshMarkdown` は検索に残る旧版を使わず、時刻IDの重複や手書きの行も含めて全文を取得し、端末表示でだけ制御文字を置換することを確認します。`TestPostMetadataLifecycle` はタイトル変更・タグ追加・タグ削除で版を順に指定し、本文や対象外のタグを保持することを検証します。

`TestConcurrentPostUpdatesAfterTag` は別プロセスのタグ更新で版が進んだときに、後続のメモ編集・削除、改名、タグ操作がロック取得後のGETだけで終了することを確認します。`TestPostMetadataDraft` は下書きの改名・タグ更新時にWIPを送らないことを検証します。`TestRenamePreservesConcurrentDraft` は、GETの直後に別の編集者が記事を下書きに戻した場合に、改名で再公開せず、変更された本文も残して版の飛びを警告することを確認します。

```sh
go test -race -run 'Test(GetPost|PostMetadata|Rename|ConcurrentPostUpdatesAfterTag|LockTimeoutBeforeRequests)' ./cmd/esa-scratchpad
```

## 記事のタグ管理

`TestTagLifecycle` は追加・削除時の送信項目をタグ配列と変更メッセージに限定し、既にあるタグを追加しても更新を送らないことを確認します。`TestTagOperationsWhileWriterHoldsLock` はメモの書き込み中に一覧だけを取得できることを検証します。テスト内で許可タグを設定するので環境変数の準備は不要です。

`TestConcurrentAddTagProcesses` は同じ状態ディレクトリを使う2プロセスで別々のタグを追加し、両方とも残ることを確認します。`TestTagConcurrentUpdateWarning` は別経路の更新でリビジョン番号が飛ぶ場合を再現し、成功時のJSONを保ったまま警告し、自動再送しないことを確認します。

```sh
go test -race -run 'Test(Tag|AllowedTags|InvalidAllowedTags)' ./cmd/esa-scratchpad
```

## 記事の編集履歴

`TestChangeReasonInRevisionMessage` は新規作成・追記・画像編集・改名・削除で、理由が変更メッセージにだけ入ることを確認します。`TestListRevisionsPage` は記事が移動した場合の一覧の絞り込みとページ送り、`TestRevisionOmitUnsafeDiff` は直前の版が同じカテゴリと確認できない場合の差分の省略を検証します。

```sh
go test -race -run 'Test(ChangeReason|Revision|ListRevisions|GetRevision)' ./cmd/esa-scratchpad
```

## 日別記事全体の復元

`TestRollback` と `TestRollbackPlain` は、最新版と復元先の下書き・公開状態が異なる両方向で、専用APIに変更メッセージと復元直前のWIPだけを送ることを確認します。`TestConcurrentRollbackAfterTag` では別プロセスのタグ更新が終わるまで復元処理が待ち、確認済みの版と一致しなくなった時点で書き込まずに終了します。

`TestRollbackRechecksBeforeWrite` は復元先の取得中に別経路で変更される場合、`TestRollbackUncertainResult` は復元の応答を失った場合や内容を検証できない場合を再現します。どちらも復元リクエストを再送しません。

```sh
go test -race -run 'Test(Rollback|ConcurrentRollback|LockTimeoutBeforeRequests)' ./cmd/esa-scratchpad
```

## プロパティベースドテスト

通常の `go test` で [rapid](https://github.com/flyingmutant/rapid) が各プロパティを100回ずつ検証します。

- `TestEntrySequenceProperty` は検索結果を0件に固定し、追加、編集、削除、改名を組み合わせます。各操作でIDと本文の対応、表示順、記事タイトル、マージの基準となる直前の版と本文を独立したモデルと照合します。
- `TestUpsertSequenceProperty` は日付指定と記事番号指定で、同一時刻で異なる識別行のメモを繰り返し作成・更新します。記事全体、タグ、既存ID、パーマリンク、版番号、再送時の書き込みの有無を独立したモデルと照合します。
- `TestListGetProperty` は記事内の並び順や本文を変えて一覧の降順・先頭行を検証し、選んだIDで取得した本文、時刻、パーマリンクを照合します。
- `TestEntryUpdateProperty` は同じ秒のメモを並べ替え、改行コード (LF・CRLF・CR) とメモの間隔を変えます。古い版ではGETだけ、最新の版では対象1件の編集・削除だけが起きることを、送信内容と記事全体で照合します。
- `TestGetPostProperty` はタイトル、日別カテゴリ、タグ、本文、下書き状態、版番号を変え、GET 1回で同じ版の情報だけをJSONに出力することを確認します。
- `TestTagOperationsProperty` は元のタグや操作を変え、対象外のタグの順序と本文を保ち、変更があるときだけ更新を送ってリビジョン番号が進むことを確認します。
- `TestListRevisionsProperty` は版番号やAPIの返却順を変えて、更新時刻をJSTで表示し、版番号の降順で要約だけを返すことを確認します。
- `TestRollbackTagsProperty` は現在のタグと復元先のタグを変え、許可外のタグが増減するときだけ拒否し、入力の並びを変更しないことを確認します。
- `TestCreationWeekdayProperty` は日付とadd/upsertを変えながら、新規作成時に対象日の曜日タグを1つだけ付与することを確認します。

試行回数を増やす場合は次のコマンドを使います。失敗した場合はrapidが出力する `-rapid.failfile` または `-rapid.seed` 付きのコマンドで再現し、最小の失敗例を固定テストに加えます。

```sh
go test -count=1 -run Property ./cmd/esa-scratchpad -rapid.checks=10000
```

## ミューテーションテスト

[gremlins](https://github.com/go-gremlins/gremlins) で条件式や演算子を変え、テストが失敗するかを手元で確認します。ツールのビルドにはGo 1.27以上を使います。

```sh
go install github.com/go-gremlins/gremlins/cmd/gremlins@v0.10.2
RAPID_NOFAILFILE=true gremlins unleash --schemata --workers=2 --test-cpu=2 --output-statuses lc ./cmd/esa-scratchpad
```

`RAPID_NOFAILFILE=true` は、意図的に壊したコードでの失敗例を通常のテスト用に保存しないための指定です。

`Lived` の行で、変異により出力や送信内容がどう変わるかを調べます。差が出る入力があればテストに追加し、通常のテストとgremlinsを再実行します。タイムアウトやビルド失敗は検出に数えません。本文の取り違えやタグの消失など、演算子の変更だけでは再現しにくい不具合は、記事全体を照合するテストで確認します。
