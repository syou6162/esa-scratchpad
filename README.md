# esa-scratchpad

[esa.io](https://esa.io) のラクガキ帳（日報スクラッチパッド）を操作する CLI ツール。

日付ごとのスクラッチパッド投稿に対して、エントリの追加・編集・削除やタイトル変更を行えます。

## インストール

Go 1.26 以上で `main` のCLIをインストールします。

```bash
go install github.com/syou6162/esa-scratchpad/cmd/esa-scratchpad@main
esa-scratchpad --help
```

インストール先は `go env GOBIN` で確認できます。空の場合は通常 `$(go env GOPATH)/bin` です。このディレクトリを `PATH` に追加してください。

以前のバイナリがある場合は、`command -v esa-scratchpad` で実行されるファイルを確認し、新しいインストール先を `PATH` で優先してください。環境変数と既存の記事はそのまま使えます。

### 環境変数

| 変数名 | 必須 | 説明 |
|--------|------|------|
| `ESA_SCRATCHPAD_ACCESS_TOKEN` | Yes | esa.io API アクセストークン（write権限が必要） |
| `ESA_TEAM_NAME` | Yes | esa.io チーム名 |
| `ESA_CATEGORY_PREFIX` | Yes | カテゴリプレフィックス（例: `日報/ラクガキ帳`） |
| `ESA_POST_NAME` | No | 投稿名（デフォルト: `ラクガキ帳`） |

## 使い方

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

### 共通オプション

| フラグ | 短縮 | 説明 | デフォルト |
|--------|------|------|-----------|
| `--date` | `-d` | 対象日付（YYYY-MM-DD） | 今日（JST） |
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

通常モード:
```
✓ エントリを投稿しました
  投稿: https://yasuhisa.esa.io/posts/12345
  タイムスタンプ: 15:30
```

JSON モード (`--json`):
```json
{
  "success": true,
  "post_url": "https://yasuhisa.esa.io/posts/12345",
  "post_number": 12345,
  "timestamp_id": "153000123456",
  "action": "add"
}
```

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
