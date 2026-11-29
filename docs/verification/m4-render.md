# M4 の形式間変換の実表示

自作の [Markdown 原稿](../../testdata/m4/harbor.md) と [HTML 原稿](../../testdata/m4/harbor.html) を CLI で HTML と EPUB に変換し、Chrome 158.0.8127.88 で横書き表示した。CBZ には M2 の自作画像 2 枚を使った。HTML は生成した単一ファイルを開き、EPUB は生成した書庫から本文 XHTML と同梱 CSS・画像を展開した。macOS 27.2.1 arm64、1024 × 768 CSS px、端末ピクセル比 1 での測定値とハッシュを保存した。[測定記録](m4-render/measurements.txt)

| 入力 | HTML の画面 | EPUB 本文の画面 |
| --- | --- | --- |
| Markdown | [波止場の写生帳](m4-render/markdown-html.png) | [波止場の写生帳](m4-render/markdown-epub.png) |
| HTML | [波止場の写生帳](m4-render/html-html.png) | [波止場の写生帳](m4-render/html-epub.png) |
| CBZ | [信号と屋根](m4-render/cbz-html.png) | [信号と屋根](m4-render/cbz-epub.png) |

## 本文と目次

どちらの原稿でも、大見出し「波止場の写生帳」、小見出し「灯の棚」、本文、箇条書きの「白い帆」「青い帆」、引用「潮を待つ。」、コード `lamp = 3` の順に、各行の矩形が重ならず上から下へ並んだ。2 項目の上端の間隔は 40 px だった。「赤」には斜体、「白」には太字、箇条書きには黒丸、コードには等幅フォントが適用された。原稿中の「灯の記録」は指定の URL を持つリンクとして表示された。目次の「灯の棚」をクリックすると、HTML の目次と EPUB の nav.xhtml の双方から本文の小見出しに到達した。

Markdown 入力と HTML 入力の PNG は、HTML 出力同士、EPUB 出力同士でそれぞれバイト単位で一致した。画像の位置・書体は利用するブラウザとフォントに依存する。

## 画像書籍

CBZ の `page2.png` と `page10.jpg` はこの順でデコードされ、ともに 96 × 64 px で表示された。HTML での上端は 56 px と 126 px、EPUB 本文では 8 px と 78 px だった。ブラウザが表示した要素の参照先を読み取り、HTML の埋め込み画像と EPUB の同梱画像のバイトを元の PNG・JPEG とそれぞれ照合した。

## 再実行

Go、Python 3、websockets の同期クライアント、Chrome または Chromium を使う。ブラウザは環境変数 `CHROME` で指定できる。異なる一時プロファイルで 2 回実行し、6 点の PNG、変換物の SHA-256、座標、目次の到達先を含む測定記録が一致した。

```sh
mkdir -p /tmp/fumiloom-m4-render
python3 scripts/m4_render.py /tmp/fumiloom-m4-render > /tmp/fumiloom-m4-render/measurements.txt
```

専用 EPUB リーダーのページ送りと、原稿中の外部リンク先の表示は未検証。
