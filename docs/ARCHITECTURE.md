# 変換パイプライン

CLI は入力ファイルと出力先を管理し、ルートパッケージの Convert を呼ぶ。同じ API をライブラリから利用できる。

```go
diagnostics, err := fumiloom.Convert(ctx, manuscript, destination, fumiloom.Options{
    From: "aozora", To: "epub", Strict: true,
    Modified: "2026-11-28T00:00:00Z",
})
```

| 契約 | 責務 |
| --- | --- |
| reader.ReadEncoded(ctx, io.Reader, format, encoding) | 範囲制限、符号化と構文の検査、原文位置付き IR と診断を返す |
| document.Document.Validate() | タグ、文字、位置、サイズ、親子関係を検証する |
| fumiloom.Transform | context と変換専用 Document を受け取る関数。診断と error を返す。Options.Transforms の指定順で適用し、各段階で再検証する |
| writer.Write(ctx, io.Writer, format, document) | 検証済み IR を静的に選択した形式へ書き出す。直接利用時にも IR を検査する |
| fumiloom.Convert | 診断集約、出力能力の検査、strict、キャンセル、入出力エラー伝播を担う。To が空なら検証で終了する |

依存は cmd → fumiloom → reader / writer → document。reader は internal/decode から Unicode テキストと元バイト位置への写像を受け取る。マッピング表はビルド時に埋め込む。Reader はファイルを開かず画像の論理参照を作る。Convert が明示された Resolver から画像を取得し、内容と使用量を検査する。標準 Resolver はローカルの許可 root 内だけを扱う。

Reader は先頭の明示ヘッダーと本文を解釈し、IR 0.3 の段落・見出し・区切り・画像、テキスト・ルビ・改行・未知注記および組版意図を組み立てる。根拠のない書誌推定は行わない。Convert は Options の書誌指定を適用し、順序付き Transform の後で IR と診断を検査する。UTF-8 専用の旧 reader.Read は互換エントリポイントとして残る。

JSON は未知注記・元バイト位置を保持する。HTML と EPUB は本文に未知注記の文字列を残し、解釈できなかったことを Reader の警告で伝える。出版更新日時を HTML に格納できるようになったため、M0 にあった日時欠落の警告はこの経路では発生しない。変換が実際に情報を落とす場合は Transform から警告を返し、strict は出力前に失敗する。外部著者の Transform が独自の変更を行う場合、その診断も実装側の責任となる。

既存の io.Reader / io.Writer は呼び出し元が所有する。すでにブロックした任意ストリームの中断と書き込まれたバイトの巻き戻しは呼び出し元の責任。CLI は一時ファイルを使い、失敗時の部分出力を公開しない。具体例は convert_test.go、ファイルの契約は [CLI](CLI.md) を参照。

章と目次は変換後のブロック列から導出する。HTML と EPUB の本文は共通の描画処理を使用する。HTML は自己完結するよう画像を埋め込み、画像再掲を含む Base64 合計を 64 MiB に制限する。EPUB は資源 ID ごとに画像を格納する。JSON は検証済み記述子と参照を保存する。能力差と strict の判定は Writer の診断を Convert が集約して行う。[設計判断](adr/0004-japanese-publishing.md)

## 高度な注記

Reader はデコード済み本文を拡張書記素境界で扱い、元バイト位置を持つ構造を組み立てる。外字は原注記から参照を作り、Convert が外字ポリシーとローカルの対応表を適用する。画像外字は挿絵と同じ資源検証を通る。Writer は順序付きの子を再帰的に描画し、IR Validator が深さ・総数・文字量を制限する。原稿順、訓点、親文字に対する読みを別々に保持する。[ADR 0005](adr/0005-advanced-annotations.md)

## 複数形式と保存済み IR

入力・出力は [静的な形式登録と能力行列](FORMATS.md) に従って選択する。Markdown・HTML・XHTML の Reader は受理した要素を IR 0.5 の型付き構造へ変換する。JSON の Reader はスキーマと保存された原位置を検査する。ZIP は指定されたエントリを文書 Reader に渡し、画像は書庫に限定した Resolver を使う。CBZ は検証した画像を原稿順に持つ IR を作る。Writer は入力形式と独立に出力を生成し、能力不足について実文書の該当箇所を診断する。[ADR 0006](adr/0006-multi-format-engine.md)

## ローカルサービスと Studio

CLI、REST、Studio、MCP は `application` を通して同じ変換ロジックを使う。共通要求は設定と明示したストリームを持ち、各インターフェースが実ファイル、multipart、または許可 root の I/O を仲介する。Core の `Convert` と `Batch` は引き続き Go から利用できる。[ADR 0008](adr/0008-ecosystem.md)
