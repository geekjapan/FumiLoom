# FumiLoom 0.1.1

[0.1.0](https://github.com/geekjapan/FumiLoom/releases/tag/v0.1.0) からの変更点です。配布バイナリを Go 1.26.12 で再ビルドしました。旧版からの更新には、OS と CPU に合う ZIP をお選びください。

## 変換の変更点

- 青空文庫形式で `--web-novel` を指定すると、前書き・後書き、柱、区切り線、ページの左右中央、EPUB の表紙指定を扱えます。既定の注記の解釈は従来どおりです。柱と左右中央は代替表示になり、警告が出ます。[対応表と変換例](WEB_NOVEL.md)（[#72](https://github.com/geekjapan/FumiLoom/issues/72)）
- 挿絵や表紙に、標準 XMP を 1 件含むベースライン JPEG を使えるようになりました。Exif と拡張 XMP は引き続き対象外です。画像のメタデータは EPUB と HTML に残るため、公開したくない作者名や位置情報は変換前に削除してください。[画像の条件](RESOURCES.md)（[#74](https://github.com/geekjapan/FumiLoom/issues/74)）

Web 小説の拡張で保存した [IR 0.5](DOCUMENT_IR.md) の `role` や中央寄せの指定は、旧版では読み込めない場合があります。再変換には 0.1.1 をお使いください。

## ビルドと検証

- Go 標準ライブラリの脆弱性に対応するため、配布と CI のツールチェーンを 1.26.11 から 1.26.12 に更新しました。ソースからビルドする場合も、修正を含む Go をお使いください。（[#75](https://github.com/geekjapan/FumiLoom/issues/75)）
- Windows CI で EPUBCheck の ZIP を検証後に Python で展開し、書籍の変換試験を実行できるようにしました。（[#76](https://github.com/geekjapan/FumiLoom/issues/76)）

## 既知の制約

バッチ出力には利用者が管理しハードリンクを作成できるディレクトリが必要。時間切れ時の中断は借用ストリームや利用者の Transform が制御を返す時点に依存する。強制終了で確定前の一時ファイルが残る場合がある。

実書籍には対象外の注記や外字があり、通常モードで警告が出る場合がある。全 HTML5/CommonMark、ZIP64、固定レイアウト EPUB、JIS 第2面、割り注の自動二行割付は対応範囲外。異体字の字形と改丁の表示はフォント・読書環境に依存する。

配布 ZIP は配布者署名・公証を受けていません。同じリリースの `SHA256SUMS` と照合し、展開後に `fumiloom version` で版とソースコミットを確認してください。ZIP に SBOM、第三者権利表示、ビルド来歴を収録しています。[配布手順](DISTRIBUTION.md)・[受入証跡](verification/FINAL_ACCEPTANCE.md)
