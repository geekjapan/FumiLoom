# M2 日本語組版の実表示

2026-11-28、macOS 27.2.1 arm64 の Google Chrome 158.0.8127.88 で、自作書籍『海辺の信号帳』の縦書き・横書きを確認した。生成した単一 HTML と、生成した EPUB を展開した第 1 章 XHTML をそれぞれ開いた。XHTML は同梱の CSS と画像への相対参照を保ったまま表示した。

| 形式 | 縦書き | 横書き |
| --- | --- | --- |
| HTML（目次・全章） | [画面](m2-render/vertical-html.png) | [画面](m2-render/horizontal-html.png) |
| EPUB（第 1 章 XHTML） | [画面](m2-render/vertical-epub.png) | [画面](m2-render/horizontal-epub.png) |

## 観測

画面は 1024 × 768 CSS px、端末ピクセル比は 1。Chrome が本文「砂浜…」に使用したフォントは Hiragino Kaku Gothic ProN W3、本文サイズは 16 px だった。座標は画面の左上を起点に測定した。小数を含む座標、各出力の SHA-256、目次の遷移先を[測定記録](m2-render/measurements.txt)に残した。

| 測定対象 | 縦書き | 横書き |
| --- | --- | --- |
| 「砂」から「浜」の原点まで | 同じ x で下に 16 px | 同じ y で右に 16 px |
| 「砂浜…」から「記録…」の段落へ | 左に 99.81 px | 下に 99.81 px |
| 「記録…」の二字下げ | 上端から 32 px 下 | 左端から 32 px 右 |
| 縦中横「07」の外接矩形 | 16 × 16 px | 21.03 × 16 px |

四つの表示で「風向」の傍点が `dot`、ルビ「ひ」の親文字が太字、「NW」と「午後の当番…」が横書きだった。灯の PNG は原寸 96 × 64 px で表示された。各目次の「夜の信号所」をクリックし、対象見出しへの遷移と第 2 章の小屋の JPEG のデコード（96 × 64 px）を確認した。

## 再実行

Go、Python 3、Python パッケージ websockets の同期クライアント、Chrome または Chromium を使用する。記録時は Python 3.13.12、websockets 16.0。Chromium 系ブラウザーの実行ファイルは環境変数 `CHROME` で指定できる。スクリプトは CLI をビルドし、一時ディレクトリに書籍とブラウザープロファイルを作る。

```sh
python3 scripts/m2_render.py /tmp/fumiloom-m2-screens
```

検証は警告を許容する通常モードで行った。自作原稿には改丁・改段も含まれ、HTML は改丁と改段、EPUB は改段の代替表現を診断した。上記の画面は連続表示で、読書端末によるページ割り、見開きの表裏、ユーザー指定フォントの優先順位は未検証。

## 読書システム・他環境

Apple Books 9.0 のライブラリへの取り込みと iCloud 同期はこの試験の対象外。macOS の Quick Look に同じ EPUB のサムネイルを要求したが、待機中に画像を取得できず終了した。Windows、電子ペーパー端末、EPUB 専用読書システムでのページ送りは未実施。
