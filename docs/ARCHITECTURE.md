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
| reader.Read(ctx, io.Reader, format) | 範囲制限、UTF-8 と構文の検査、原文位置付き IR と診断を返す |
| document.Document.Validate() | タグ、文字、位置、サイズ、親子関係を検証する |
| fumiloom.Transform | context と変換専用 Document を受け取る関数。診断と error を返す。Options.Transforms の指定順で適用し、各段階で再検証する |
| writer.Write(ctx, io.Writer, format, document) | 検証済み IR を静的に選択した形式へ書き出す。直接利用時にも IR を検査する |
| fumiloom.Convert | 診断集約、出力能力の検査、strict、キャンセル、入出力エラー伝播を担う。To が空なら検証で終了する |

依存は cmd → fumiloom → reader / writer → document の一方向。IR は出力のタグや CSS を含まない。M0 に画像やフォントの解決処理はなく、注記中のパスや URL は文字列として扱う。

JSON は未知注記と位置を保持する。HTML と EPUB は未知注記の文字列を本文に残し、解釈できなかったことを Reader の警告で伝える。HTML は明示した出版更新日時を保持できないため metadata-modified-omitted を返す。これは文書全体への診断で、位置は空範囲 [0,0)。strict では出力前に失敗する。別の Writer が必要になれば、その能力差をここで評価する。

既存の io.Reader / io.Writer は呼び出し元が所有する。すでにブロックした任意ストリームの中断と書き込まれたバイトの巻き戻しは呼び出し元の責任。CLI は一時ファイルを使い、失敗時の部分出力を公開しない。具体例は convert_test.go、ファイルの契約は [CLI](CLI.md) を参照。
