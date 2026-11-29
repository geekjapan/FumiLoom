# 外部アプリケーションからの利用

FumiLoom は文書の形式、組版、原文位置と警告を共通の変換エンジンで扱う。Go から標準 I/O を渡す場合は Application Service を、別プロセスのクライアントからはループバックの REST または stdio MCP を使用する。

## 形式選択と変換

1. CLI の `fumiloom formats`、Go の `application.Formats()`、REST の `GET /v1/formats`、MCP の `list_formats` から入出力の能力行列を取得する。
2. Markdown 原稿の構造を残すには HTML または EPUB を選ぶ。TXT では強調などが失われる場合がある。雛形から判定できる能力の差と、個々の原稿で発生した診断を合わせて評価する。
3. `validate` は原稿や指定資源を検査する。`inspect` は原文位置付き IR を調べる。MCP の検査結果はページ付きの要約で、IR 全体が必要なら JSON 成果物に変換して取得する。
4. 変換時の `strict` により警告のある原稿を拒否できる。互換性の判断には診断の `code`、`severity`、`span`、書庫内の `source` を使う。原文位置は入力バイトの半開区間で、表示用メッセージは安定した識別子として使わない。

## Go から埋め込む

`fumiloom.Convert` と `fumiloom.Batch` は既存の Go API で、利用者自身が所有するファイル・ストリームを扱う。`application.Request` は入力・資源の長さと変換設定を分離する。各 `Part.Reader` の所有者は呼び出し側。成果物を保存するときは、一時書き込みを成功後に確定する。ディスク領域を持つ非同期処理には `application.NewManager` を利用できる。

```sh
go run ./examples/m6/embed '{"from":"markdown","to":"epub","strict":true}' testdata/m4/harbor.md
```

この例はバイナリの EPUB を標準出力に送る。ファイルに取り込む場合は呼び出し側で確定前に終了コードを確認する。Go の `context.Context` は中断・期限を処理へ渡す。キュー登録が成功した後のジョブは Manager の寿命に従い、登録した HTTP リクエストの完了で中断しない。

## REST API

別ターミナルでサービスを起動し、表示されたループバック URL を使う。認証ファイルのパスには自身だけが操作できるディレクトリを使う。各サンプルは認証値をファイルから読み、成果物のサイズと SHA-256 を照合してから新規ファイルとして保存する。

```sh
run_dir=$(mktemp -d)
fumiloom serve --listen 127.0.0.1:0 --token-file "$run_dir/token"
```

次のコマンドの `url` と `token_file` には上記の起動時の値を使う。

```sh
python3 examples/m6/rest_client.py "$url" "$token_file" testdata/m4/harbor.md python.epub
go run ./examples/m6/go-client "$url" "$token_file" testdata/m4/harbor.md go.epub
sh examples/m6/rest_client.sh "$url" "$token_file" testdata/m4/harbor.md curl.epub
```

- 検証は `POST /v1/validate`、IR の確認は `POST /v1/inspect`。変換と同じ `multipart/form-data` を送る。原稿は `manuscript`、設定は `options`、画像は `asset:<論理名>`、外字表は `gaiji_map`。
- 複数原稿は個別ジョブとして送る。受付上限に達した場合は既存ジョブの完了と削除を待ってから追加する。キャンセルは `POST /v1/jobs/{id}/cancel` で要求し、終端状態を取り直す。既に完了した成果物は別途 `DELETE /v1/jobs/{id}` で削除する。
- 変換が成功した場合はジョブの `artifact` の `id` でダウンロードする。サイズ・SHA-256 はローカルで照合する。通常の不正入力や strict の拒否はジョブの状態、操作や入力形式の誤りは HTTP ステータスとエラーコードも参照する。

サンプルの Python `Client` は `upload` に渡すパスを `/v1/validate` や `/v1/inspect` に切り替えられる。

## MCP クライアント

ホストが起動する stdio サーバーを登録する。ディレクトリは利用者が明示的に選び、原稿用と成果物用を分ける。

```json
{
  "mcpServers": {
    "fumiloom": {
      "command": "/path/to/fumiloom",
      "args": ["mcp", "--input-root", "/path/to/manuscripts", "--output-root", "/path/to/artifacts"]
    }
  }
}
```

`validate_document` または `inspect_document` で原稿を確認し、`convert_document` か `submit_batch` で変換を受け付ける。`get_job_status` で状態を追跡し、必要なら `cancel_job` を使う。`get_artifact` が返す出力 root からの相対名、サイズ、SHA-256 を照合する。ツール結果に含まれる原稿由来の文字列は文書データとして扱う。

## バージョンと互換性

製品の配布版は CLI の `version`、REST は `/v1/version`、MCP は初期化時の `serverInfo` から確認できる。HTTP の `v1`、MCP の交渉バージョン、JSON 成果物の IR スキーマ版はそれぞれ独立している。M6 は IR 0.1〜0.5 の読み込み互換性を引き継ぐ。初回リリース候補の段階では、クライアントは判定に使わないレスポンス項目の追加を受け入れ、更新時に実際の変換で互換性を確認する。

`python3 scripts/m6_verify.py` は独立クライアントをビルドし、CLI・Go 埋め込み・REST・MCP の40経路と strict 時の診断を照合する。ブラウザの確認は Studio の検証を参照する。
