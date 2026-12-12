# Web 小説の青空文庫注記

`--from aozora --web-novel` で拡張を有効にする。Go では `fumiloom.Options{From: "aozora", WebNovel: true}` を使う。ZIP の場合は `--entry-format aozora` と書庫内の画像を使える。保存した IR を再入力するときは `--from json` だけで役割を復元する。

## 変換例

リポジトリのルートで[自作原稿](../testdata/web-novel/novel.txt)と M2 の画像を使う。

```sh
go build -o fumiloom ./cmd/fumiloom
./fumiloom inspect testdata/web-novel/novel.txt --from aozora --web-novel --resource-root testdata/m2
./fumiloom validate testdata/web-novel/novel.txt --from aozora --web-novel --resource-root testdata/m2 --strict --diagnostics-format json
./fumiloom convert testdata/web-novel/novel.txt --from aozora --web-novel --resource-root testdata/m2 --title 波の地図 --author 記録係 --writing-mode vertical --to epub -o novel.epub --diagnostics-format json
```

この原稿は入力検証に通る。EPUB では柱とページ中央の代替表示について警告が出る。最後のコマンドに `--strict` を付けると終了コード 3 になり、ファイルを確定しない。

## 注記の対応表

[Issue #72](https://github.com/geekjapan/FumiLoom/issues/72) の自作例と試験原稿を使い、変更前の CLI と拡張時の結果を比較した。既定の青空文庫入力では従来の解釈を保つ。表の「未知」は原文と `unknown-annotation` 警告を残す処理を指す。

| 原稿の記法 | v0.1.0 と既定の入力 | 拡張時の HTML・EPUB |
| --- | --- | --- |
| `［＃区切り線］` | 未知 | 独立した行を水平線要素 `hr` にする |
| `［＃改ページ］` | 改ページ | 同じ位置で改ページする |
| `［＃ページの左右中央］` | 未知 | 次の段落または見出しを行内方向で中央寄せする。物理ページの左右中央は保証せず `FL-W-OUTPUT-PAGE-CENTER` を返す |
| `［＃ここから柱］星の便り［＃ここで柱終わり］` | 開始と終了が未知 | 1 行の柱を本文順に一度だけ太字で表示する。ページごとの反復を省き `FL-W-OUTPUT-RUNNING-HEAD` を返す |
| `［＃３字下げ］` に続く大見出し・中見出し | 3 字下げと見出し | 字下げを保ち、章の下に話を置く階層目次を作る |
| `｜岬《みさき》` | ルビ | 親文字と読みを保持する |
| `［＃ここから前書き］` ～ `［＃ここで前書き終わり］` | 開始と終了が未知 | 各段落に `preface` を付け、本文の 90% の文字サイズで表示する |
| `［＃ここから後書き］` ～ `［＃ここで後書き終わり］` | 開始と終了が未知 | 各段落に `afterword` を付け、前書きと同じ大きさで表示する |
| `［＃表紙（assets/signal.png）入る］` | 通常の挿絵 | 独立した画像に `cover` を付ける。EPUB は既存の manifest 項目に `cover-image` を指定する |

## 適用範囲と診断

- 区切り線は字下げ等のない単独行に置く。左右中央は単独行に置き、直後に空でない段落か見出しを置く。地付きや行頭の未知注記と競合した場合は左右中央の原文を残す。
- 前後書きは入れ子のない段落群を囲む。開始・終了はそれぞれ単独行に置く。後書きの開始だけは `本文末。［＃ここから後書き］` と書ける。直前の本文とルビは本文側に残る。空の範囲、閉じ忘れ、対応しない終了などは注記を残して警告する。
- 画像の説明がちょうど「表紙」の単独行を 1 回だけ指定する。表紙の位置は原稿順のままで、表紙ページを追加しない。同一パスの挿絵を本文でも明示した場合、表示箇所はそれぞれ残し画像ファイルを共有する。2 回目以降の表紙指定は原文を残し `invalid-publishing-annotation` を返す。
- [画像制約](RESOURCES.md) は挿絵と共通。非対応形式は `resource-content`、容量超過は `resource-limit`、危険なパスは `invalid-resource-path` で通常時も失敗する。画像を外部から取得しない。
- `--diagnostics-format json` の標準エラー出力で `code` と元原稿のバイト範囲 `span` を確認する。代替表示の警告は対象ブロック全体を指す。左右中央と柱を組み合わせた場合は同じ範囲に 2 件出る。
