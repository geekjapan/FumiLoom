# 形式ごとの変換能力

`fumiloom formats` は、入力を `readers`、出力を `writers` として JSON で返す。Go では `format.Readers()` と `format.Writers()` で同じ一覧を取得できる。個別の形式を調べるには `format.LookupReader("markdown")` や `format.LookupWriter("epub")` を使う。返されたスライス・マップの変更は次の問い合わせに影響しない。

| 記号 | API の値 | 読み方 |
| --- | --- | --- |
| ◎ | `full` | 対応プロファイル内で構造または値を保持する |
| △ | `conditional` | 資源、入力記法、文脈などの条件に従う |
| 代 | `fallback` | 見える文字や別の表現で伝える |
| 欠 | `loss` | 成果物にその情報を含めない |
| — | `unsupported` | その形式の入力記法・出力表現として扱う機能がない |

表は形式を選ぶための目安で、strict の成否は実際に読み込んだ文書と警告で決まる。例えば単純なルビは HTML に保持できるが、TXT では親文字と読みを括弧で並べ、元のルビ範囲に `FL-W-OUTPUT-RUBY` を返す。元位置やアーカイブのエントリ名は編集用 IR の来歴であり、読むための形式では通常書き出さない。こうした形式固有の省略は本文の警告件数に含めない。

## 入力から IR へ

| 機能 | aozora | plaintext | markdown | html | xhtml | json | zip | cbz |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| paragraph | ◎ | ◎ | ◎ | ◎ | ◎ | ◎ | △ | — |
| heading | △ | — | ◎ | ◎ | ◎ | ◎ | △ | — |
| hard-break | ◎ | — | ◎ | ◎ | ◎ | ◎ | △ | — |
| soft-break | — | — | ◎ | △ | △ | ◎ | △ | — |
| list | — | — | ◎ | ◎ | ◎ | ◎ | △ | — |
| quote | — | — | ◎ | ◎ | ◎ | ◎ | △ | — |
| code | — | — | ◎ | ◎ | ◎ | ◎ | △ | — |
| rule | △ | — | ◎ | ◎ | ◎ | ◎ | △ | — |
| block-role | △ | — | — | — | — | ◎ | △ | — |
| emphasis | — | — | ◎ | ◎ | ◎ | ◎ | △ | — |
| strong | △ | — | ◎ | ◎ | ◎ | ◎ | △ | — |
| link | — | — | △ | △ | △ | ◎ | △ | — |
| ruby | ◎ | — | — | △ | △ | ◎ | △ | — |
| gaiji | △ | — | — | — | — | ◎ | △ | — |
| warichu | ◎ | — | — | △ | △ | ◎ | △ | — |
| kanbun | ◎ | — | — | — | — | ◎ | △ | — |
| layout | ◎ | — | — | △ | △ | ◎ | △ | — |
| boundary | ◎ | — | — | △ | △ | ◎ | △ | △ |
| image | △ | — | △ | △ | △ | △ | △ | ◎ |
| metadata | ◎ | ◎ | ◎ | ◎ | ◎ | ◎ | △ | — |
| unknown | ◎ | — | 代 | 代 | 代 | ◎ | △ | — |
| source-span | ◎ | ◎ | ◎ | ◎ | ◎ | ◎ | △ | ◎ |
| source-entry | — | — | — | — | — | ◎ | ◎ | ◎ |
| image-bytes | — | — | — | △ | △ | — | △ | ◎ |

## IR から出力へ

| 機能 | epub | html | json | markdown | txt |
| --- | --- | --- | --- | --- | --- |
| paragraph | ◎ | ◎ | ◎ | △ | ◎ |
| heading | ◎ | ◎ | ◎ | △ | 代 |
| hard-break | ◎ | ◎ | ◎ | △ | 代 |
| soft-break | ◎ | ◎ | ◎ | △ | 代 |
| list | ◎ | ◎ | ◎ | △ | 代 |
| quote | ◎ | ◎ | ◎ | ◎ | 代 |
| code | ◎ | ◎ | ◎ | △ | 代 |
| rule | ◎ | ◎ | ◎ | ◎ | 代 |
| block-role | △ | △ | ◎ | 欠 | 欠 |
| emphasis | ◎ | ◎ | ◎ | △ | 代 |
| strong | ◎ | ◎ | ◎ | △ | 代 |
| link | △ | △ | ◎ | △ | 代 |
| ruby | ◎ | ◎ | ◎ | 代 | 代 |
| gaiji | △ | △ | ◎ | 代 | 代 |
| warichu | △ | △ | ◎ | 代 | 代 |
| kanbun | ◎ | ◎ | ◎ | 代 | 代 |
| layout | △ | △ | ◎ | △ | 欠 |
| boundary | △ | △ | ◎ | 代 | 代 |
| image | △ | △ | ◎ | 代 | 代 |
| metadata | ◎ | ◎ | ◎ | △ | △ |
| unknown | 代 | 代 | ◎ | 代 | 代 |
| source-span | 欠 | 欠 | ◎ | 欠 | 欠 |
| source-entry | 欠 | 欠 | ◎ | 欠 | 欠 |
| image-bytes | △ | △ | 欠 | 欠 | 欠 |

## 入力条件

青空文庫の `rule` と `block-role` は [Web 小説の拡張](WEB_NOVEL.md)で有効になる。HTML と EPUB は役割をクラスで表し、柱を一度だけ表示する。Markdown と TXT は役割を省略し `FL-W-OUTPUT-ROLE` を返す。

- `paragraph` は本文の段落、`hard-break` と `soft-break` は段落内の明示改行と折り返しを示す。HTML/XHTML は段落・見出し内のソース改行をソフト改行にする。コードや文字参照の改行は文字列として保持する。plaintext は行単位で段落を作る。先頭の `#!fumiloom` 書誌ヘッダーは plaintext、aozora、markdown に共通する。
- aozora の見出しは大・中・小の 3 段階。太字は組版指定で保持する。傍点や縦中横・字下げは `layout`、改ページ・改丁・改段は `boundary` に含む。外字は原注記から解決方針と対応表に従って処理する。[対応注記](ADVANCED_ANNOTATIONS.md)
- Markdown は対応する見出し、引用、リスト、コード、リンク、強調などを解釈する。HTML/XHTML はプロファイル内の要素・属性を検証する。例えばルビには親文字と一つの読みを使う。局所組版・割り注・区切りは対応する FumiLoom のクラスに限って読み取る。未知の受動要素は子の内容を取り込み、能動要素や危険な参照はエラーとなる。
- `image` は論理画像参照と代替文、`image-bytes` は形式自体が運ぶ画像本体を指す。本文内の相対参照は明示した Resolver で解決する。HTML/XHTML では対応する PNG/JPEG の埋め込みも検証する。JSON は保存した記述子と画像内容を照合する。[画像資源](RESOURCES.md)
- テキスト入力は `utf-8`、`shift_jis`、`cp932` に対応し、JSON は `utf-8` のみ。ZIP は原稿エントリ・形式・文字コードを明示し、同じ書庫内だけで資源を解決する。ZIP の各機能は選んだ Reader に従う。CBZ は文字コード指定を受け付けず、画像の自然順から論理ページと改ページを構成する。[文字コード](encoding.md)・[ZIP と CBZ](ARCHIVES.md)
- `source-span` は元入力のバイト範囲、`source-entry` は書庫内の論理名。JSON から復元した既存の Span は元原稿を指す。JSON 構文エラーの診断では転送された JSON のバイト範囲を使う。

## 出力条件

- 各 Writer は文字列を UTF-8 で出力する。EPUB は本文を XHTML としてパッケージ内に置く。HTML は検証済み画像を埋め込み、EPUB は画像を同梱する。JSON は画像記述子を保存する。Markdown/TXT は画像を代替文で示す。
- HTML/EPUB は HTTP(S) と生成した見出しへのリンクを出力する。解決先のない相対参照は表示文字を残して `FL-W-OUTPUT-LINK` を返す。割り注の明示改行と改丁・改段は文脈により配置できる範囲が変わる。外字の表示は解決結果と閲覧環境の字形に従う。[高度注記の出力](ADVANCED_OUTPUT.md)・[章と目次](NAVIGATION.md)
- Markdown/TXT は書誌をヘッダー、画像はラベル、ルビは「親（読み）」で表す。Markdown では複数行見出しを一行にまとめ、空段落は空白に変換する。コードにはフェンスやコードスパンを使い、その構文に従い必要な改行を調整する。TXT は見出しや箇条書きの記号、リンク先の括弧書きを本文に含める。Markdown は太字を強い強調で表現できる。改行をまたぐ強調・リンクや、入れ子と隣接で強調の区切りを表せない箇所は文字を残し、対象範囲に `FL-W-OUTPUT-INLINE-FORMAT` を返す。両形式で縦組みや字下げの配置、元画像は出力から欠落する。
