# EPUB 専用読書システムでの受入

試験原稿は自作の『海辺の信号帳』と『峠の校字帳』。各原稿を FumiLoom CLI で縦書き・横書き EPUB に変換し、calibre の単体 E-book viewer に EPUB ファイルを直接渡した。読書システム自身のページ送り・目次・文字サイズ変更を操作し、その読書ペインから画面と実測値を採取した。

| 読書システム | 環境 | 受入範囲 |
| --- | --- | --- |
| calibre E-book viewer 9.19.0 | macOS 27.2.1、arm64 | EPUB の読み込み、縦横組版、注記、画像、章移動、目次、内部リンク、文字サイズ、書体、見開きの列幅を確認 |
| Apple Books 9.0 | 同 Mac に存在 | 未実施。個人ライブラリへの登録とクラウド同期を避けるため、試験用アカウントでの手動受入が残る |
| calibre、Thorium Reader | Windows、Linux | 両 OS に配布版あり。専用アプリでの表示は未検証 |
| Thorium Reader | macOS | 専用アプリでの表示は未検証 |
| 電子ペーパー端末 | 実機 | 未検証。フォント、物理ページ、見開きの左右は機種別に確認する |

[calibre の対応 OS](https://calibre-ebook.com/download)・[Thorium Reader](https://www.edrlab.org/software/thorium-reader/)・[EPUBCheck とブラウザーによる既存証跡](verification/M4.md)

## 表示と操作の結果

- 『海辺の信号帳』では「砂」「浜」が縦書きでは上から下、横書きでは左から右へ進み、二字下げ、縦中横「07」、傍点、ルビ「灯／ひ」、96 × 64 px の PNG と JPEG を確認した。[横書き](verification/m5-reader/m2-horizontal.png)・[縦書き](verification/m5-reader/m2-vertical.png)
- 『峠の校字帳』では強調とルビを含む縦中横、親文字に解決済み外字を含む「峰星／みねぼし」、割り注「前／後」、訓点「渡・ル・二」を観測した。「葛」と U+E0100 が読書ペインの本文に残ることを照合した。異体字の画素差の既存記録は Chrome とそのフォントでの結果。[横書き](verification/m5-reader/m3-horizontal.png)・[縦書き](verification/m5-reader/m3-vertical.png)・[以前の字形試験](verification/m3-render.md)
- PageDown で「朝の校合」から「午後の照合」へ、PageUp で元の章へ戻った。単体ビューアーの目次パネルで第1章の下に「観測札」、その下に「対岸から」が表示された。「夜の信号所」を選択すると、本文は同名の第2章と小屋の JPEG に切り替わった。起動引数による目次指定は、最初のページに戻る場合を観測した。[目次の階層](verification/m5-reader/m2-toc-first.png)・[章移動後](verification/m5-reader/m2-toc-second.png)別の自作原稿では本文リンク「到着へ」をクリックし、第2章「到着」の本文を確認した。[計測 JSON](verification/m5-reader/calibre.json)
- 専用リーダーの一時プロファイルで文字サイズを拡大した。別の同一書籍の試行で読書設定の「Preferences → Fonts → Serif family」を変更し、「砂浜に…」の実描画フォントを Qt WebEngine から取得した。丸ゴシックは HiraMaruProN-W4、明朝は HiraMinProN-W3 で、それぞれ21グリフだった。[丸ゴシック](verification/m5-reader/m2-horizontal-spread.png)・[明朝](verification/m5-reader/m2-horizontal-mincho.png)
- 横書きで Ctrl+] により1画面の列数を増やすと、読書ペインの幅813 CSS pxに対して1列の幅が813から386 pxに変化した。列数を増やしても短い章では第2列に本文が出ない場合がある。改ページ位置で表示用 CSS の `break-before: page` は残ったものの、このページ組みでは次見出し「対岸から」が「朝の信号所」と同じ列に載った。改丁の `recto` 指定も保持されていたが、短い章の物理的な表裏は確定できない。ページ割りを安全に共通化できる根拠が得られるまで、読書システム依存の制約として扱う。

本文リンク試験の再実行中に一度、リンクを選んだ時点で calibre が終了した。macOS の診断は QtGui のアクセシビリティ処理での SIGSEGV を示した。同じ原稿の別試行ではリンク先の本文を確認できた。観測用の入力操作、リーダー、生成物のどれが発生条件かは特定できていない。専用リーダー全般での無障害動作は未検証。

## 再実行

Go、Python 3、websockets と、現行の対象環境で起動できる calibre の `ebook-viewer` を使用する。既存プロファイルと分離した設定・キャッシュ・一時ディレクトリを各起動に割り当てる。自作原稿から生成した一時 EPUB を開き、Qt WebEngine のループバック限定の観測口で読書ペインを照合する。変換エンジン側の依存には含まれない。[単体ビューアーの起動と目次指定](https://manual.calibre-ebook.com/generated/en/ebook-viewer.html)・[環境変数](https://manual.calibre-ebook.com/customize.html#environment-variables)・[操作一覧](https://manual.calibre-ebook.com/viewer.html)

```sh
python3 scripts/m5_reader.py /path/to/ebook-viewer /tmp/fumiloom-reader-results
```

macOS の試験は公式 DMG を一時フォルダに読み取り専用でマウントして実施した。ダウンロードの SHA-256 は `207c80d80ace59cb21a4c52fa1c40843a8e860de100304e590da664db3abfb3f`。GitHub の配布 asset digest と照合し、アプリの開発者署名を `codesign --verify --deep --strict` で検証した（Kovid Goyal、Team ID NTY7FVCEKP）。FumiLoom の配布候補にアプリを同梱しない。[calibre 9.19.0](https://github.com/kovidgoyal/calibre/releases/tag/v9.19.0)

## 残る手動受入

1. クラウド同期のない試験用アカウント・ライブラリを用意し、リーダー名、版、OS、端末、文字サイズ、書体、対象 EPUB の SHA-256 を記録する。
2. 上記2作品を縦横で開く。目次の中見出しと第2章への移動、本文リンク、ページ送り・戻り、画像、ルビ・注記の親文字との対応を照合する。
3. フォントを替え、標準サイズと拡大時に割り注、訓点、縦中横、IVS の欠字・折返し・重なりを記録する。1ページと見開きで改ページ・改丁の位置、章順、左右の進行を確認する。観測した差は該当する環境・設定を添えて残す。
