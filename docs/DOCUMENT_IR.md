# Canonical Document IR

Go の `document` パッケージは文書構造と `(*Document).Validate()` による検証を定義する。Reader は文書と診断を別々に返す。従来の注記を含む文書は IR 0.3、高度な注記を含む文書は IR 0.4 を使う。Markdown とアーカイブの原稿・画像には IR 0.5 を使う。Writer は 0.1～0.5 を読み取る。各版の検証では導入前のフィールドと型を拒否する。API と JSON の互換性は暫定。

## 型と検証

| 型 | フィールドと契約 |
| --- | --- |
| Document | `schemaVersion`, `metadata`, 原文順の `blocks`、任意の `writingMode` と順序付き `resources` |
| Metadata | `title` は空白以外の文字を含む。任意の `authors` は原順の著者名配列、`identifier` は出版物の識別子。各著者名と指定した識別子は空白以外の文字を含む。`language` の対応範囲は英字 2～3 字の言語と、省略可能なハイフン＋英字 2 字の地域（例 `ja`、`en-US`）。任意の `modified` は出版物の最終更新日時を UTC の秒単位で指定する（例 `2026-11-28T08:30:00Z`）。 |
| Block | `type` は `paragraph`, `heading`, `boundary`, `image` のいずれか。見出しの `level` は大・中・小に対応する 1・2・3。省略時は 1 として描画する。`inlines` は原文順の配列。`span` はブロック全体の位置。 |
| Inline | IR 0.1～0.3 では画像以外の `text` は空でない文字列。`type: text` は本文、`type: unknown` は未対応または不正な記法の原文。`type: ruby` は親文字を `text` に、空でない読みを `reading` に持つ。`type: break` の `text` は LF 一文字で、見出し内の改行を表す。HTML/XHTML は `br` にする。IR 0.4 の訓点も `reading` を使う。 |
| Span | `start` を含み `end` を含まない元入力のバイト位置。先頭は 0。 |
| Diagnostic | `code`, `severity`, `message`, `span`。Reader の回復可能な診断は `severity: warning`。 |

空文書の `blocks`、空段落の `inlines` は `[]` とする。`null` 配列、空の見出し、逆順または重なった兄弟、親の範囲から外れた子、不明な型は検証エラーとなる。Inline の長さは 1 バイト以上とする。本文・メタデータに無効な UTF-8 や XML 1.0 の Char に含まれない文字がある場合もエラーとなる。

元入力長、デコード後の UTF-8 長、Span の終端はそれぞれ最大 8 MiB。Block と Inline は合計 100,000 個まで。Reader は追加の前に個数を検査する。ライブラリ利用者が生成した IR も、本文と読みのバイト数合計、およびメタデータのバイト数合計をそれぞれ 8 MiB までに制限する。著者名は最大 100,000 件。これらの違反は `errors.Is(err, document.ErrInvalid)` で判別できる。

## M2 の組版と資源

`writingMode` の指定値は `horizontal` と `vertical`。省略時は上位の指定を継承し、文書の既定値は横書き。文書、Block の `layout.writingMode`、Inline の `layout.writingMode` の順に局所指定を適用する。

- Block の任意の `layout` は字下げの `indent`、字上げの `raise`（各 0～99 字）、地付きの `align: "end"` を保持する。既定値は順に 0、0、空。これらは行の論理的な始端と終端を基準とする。
- Inline の任意の `layout` は縦中横の `combine`、傍点の `emphasis: "dot"`、太字の `bold` を保持する。既定値は順に false、空、false。ルビの親文字・読みを維持したまま組版を指定できる。
- `boundary` ブロックの `breakKind` は改ページの `page`、改丁の `recto`、改段の `column`。区切りの Span は元入力の 1 バイト以上を指す。`inlines` は空配列で `layout` は省略する。
- `image` ブロックには `image` Inline を一つ格納する。本文や見出しにも `image` Inline を配置できる。`resourceId` は文書の資源 ID を参照し、`text` は代替文となる。同一画像を複数箇所で参照できる。任意の `width` と `height` はこの参照箇所の表示寸法で、両方を指定する。
- `resources` の各項目は `id` と `path` を持つ。`id` は `img-` に `path` の UTF-8 バイト列の SHA-256（小文字の十六進数 64 桁）を連結した文字列。重複した ID は拒否する。解決後は `mediaType`（`image/png` または `image/jpeg`）、画像バイトの `sha256`、画像自体のピクセル寸法 `width` と `height` が加わる。Go の `Data` は JSON に出力しない。JSON を読み戻した文書では記述子だけを検証できる。
- `path` は UTF-8 の相対パスとし、区切りはスラッシュ。各部分は最大 255 バイト、全体は最大 4096 バイト。絶対パス、空要素、ドット・親ディレクトリ要素、URL、パーセント、制御文字、Windows の予約名・使用禁止文字、要素末尾のピリオド・空白を拒否する。検証自体はファイルを開かない。
- 画像は最大 128 件、画像バイトは各 8 MiB、合計 32 MiB。固有寸法・表示寸法は各辺が 1～8192 ピクセルかつ面積が 8,388,608 ピクセル以下。未解決の記述子では固有寸法を省略する。

### 章と目次

Writer の IR 0.3～0.5 JSON は、文書から計算した `navigation` を追加する。`chapters` の `start` と `end` は `blocks` の添字による半開区間。内容のある章の次にレベル 1 の見出しが現れると新章を開始する。見出しがなければ全文で一章となる。`toc` の各項目はブロックの添字 `block`、章の添字 `chapter`、見出しの `level`、文書内の見出し順を使った `anchor`、本文・ルビ親文字・画像代替文から得る `label` を持つ。直前にあるより低いレベルの祖先の `children` に格納する。中間レベルが省略された場合は存在する見出しだけを使う。

## IR 0.4 の複合注記

`children` は原文順の Inline 配列で、各子の範囲を親の `span` に含める。`marks` は親の注記記号を指す元バイト範囲の配列。各範囲は空でなく、親の内部にあり、原文順で互いに重ならない。インラインの深さは最上位を 1 と数えて最大 32、ブロックと全階層のインラインは合計 100,000 個、記号の範囲は文書全体で 100,000 個までとする。本文、読み、外字欄の文字列は合計 8 MiB までとし、XML に書ける文字かを検証する。

| `type` | 内容 | 目次のラベルに使う文字 |
| --- | --- | --- |
| `group` | 空でない `children` と空の `text`。範囲全体の縦中横などを親の `layout` に指定する。 | 子を順番に読む。 |
| `ruby` | 空でない `reading` と、親文字の `text` または空でない `children` を持つ。区間別の読みは連続するルビで表す。 | 親文字を読む。 |
| `warichu` | 空でない `children` と空の `text`。割り注の途中の明示改行は `break` の子で保持する。 | 子を順番に読む。目次では改行を空白にする。 |
| `kanbun` | 空でない `children` に親文字を持つ。`reading` に送り仮名、`text` に返り点を格納し、少なくとも一方を指定する。 | 親文字、送り仮名、返り点の順。 |
| `gaiji` | 空の `text` と `gaiji` オブジェクトを持つ。 | 解決値、画像の説明、または原文。 |

`gaiji.raw` は外字注記の原文全体。`description` は説明、`code` は原稿の符号表記、`provenance` は対応の出典を記す。`status` が `resolved` のときは出典と表示文字列 `value` が必須。`image` のときは出典と Inline の `resourceId` が必須で、説明が空なら原文を代替文にする。`preserved`（原文保持）、`unresolved`（未解決）、`ambiguous`（曖昧）、`invalid`（不正）は原文を表示する。`value` を設定できるのは `resolved` だけである。

## IR 0.5 の構造と出典

[Web 小説の拡張](WEB_NOVEL.md)は IR 0.5 を使う。最上位 Block の任意の `role` は段落の `preface`、`afterword`、`running-head` または画像の `cover`。表紙は文書全体で最大 1 件。前後書きでは最初と最後の段落の Span に開始・終了注記を含める。左右中央は対象 Block の `layout.align` を `center` にし、Span に指定行を含める。各 Inline の原位置は変えない。旧版の Reader は追加フィールドを拒否する場合がある。

文書の任意の `source` はアーカイブ内の原稿名。最上位ブロックで個別の `source` を指定でき、画像書籍の各ページはその画像エントリを指す。画像エントリの先頭に対応する論理改ページは、ページの出典名と `[0,0)` の範囲を持つ。画像の解決前は、パスと ID に加えて容量制限内の元バイトを Go の `Resource.Data` に保持できる。名称は資源パスと同じ検証を行う。子ブロックと Inline は上位の出典を継承する。各 Span はその出典の元バイトを数え、同じ出典の兄弟は原文順で重ならず、子は親の範囲に収まる。圧縮位置は使わない。診断の任意の `source` は、その `span` を数えた論理入力名を示す。JSON 構文エラーの位置は JSON 入力を数え、読み戻した IR のノードに対する診断はシリアライズ前の原稿位置を使う。

| Block の型 | 内容 |
| --- | --- |
| `heading` | レベル 1～6。省略時は 1。空の見出しでは `inlines: []`。最上位の見出しが目次と章分けの対象。 |
| `list` | `children` に一つ以上の `item` を持つ。順序付きは `ordered: true` と開始値 `start`（0～999999999）を持つ。順序なしの開始値は 0。 |
| `item`, `quote` | 内容を原文順の子ブロックに格納する。空の項目・引用も表現できる。`item` の親は必ず `list`。 |
| `code` | コード本文を一つの `text` Inline に格納する。空のコードブロックには Inline がない。 |
| `rule` | 水平区切りを示す。子ブロックと Inline は持たない。 |

新しい構造ブロックの Span は記号を含み、長さは 1 バイト以上。子ブロックの深さは最上位を 1 として最大 32 で、全階層の Block と Inline を既存の個数上限に含める。`document.WalkBlocks` は検証済み文書のブロックを親、子の順に列挙する。

`emphasis` と `strong` は空でない子 Inline 配列を持つ。`link` の子 Inline は表示ラベル、`href` はリンク先となり、ラベル内に再びリンクを配置できない。Inline の `code` は空でない `text` を持つ。`softbreak` は段落内の改行を一つの LF で表す。組版上の強制改行には既存の `break` を使う。

`document.ValidLink` は 4096 バイト以下の HTTP・HTTPS URL、フラグメント、クエリー、文書相対参照を受理する。ホストを省略した Web URL、認証情報、絶対パス、相対参照の親ディレクトリ、バックスラッシュ、空白・制御文字を拒否する。パーセント符号化は空白と有効な非 ASCII UTF-8 文字を許す。参照を検証するときに通信やファイルの読み込みは行わない。出典名とリンク先のバイト数は本文のバイト上限に含まれる。

## Reader と原文位置

`reader.Read(ctx, r, format)` は UTF-8 の入力を受け取る。`reader.ReadEncoded(ctx, r, format, encoding)` で `utf-8`、`shift_jis`、`cp932` を選べる。成功時は `*document.Document` と診断を返す。位置は入力文字コードで数えた元バイト範囲となる。先頭の UTF-8 BOM 一つを読み飛ばすが、位置は BOM を含む入力で数える。通常の段落は LF、CRLF、CR のいずれでも一行を一ブロックにする。改行バイトはブロック範囲から除く。途中の空行は空段落とし、終端の改行だけで追加の段落を作らない。空ファイルと BOM だけの入力は空文書になる。空白のトリミングや Unicode 正規化は行わない。

`modified` は年 0001～9999 の有効な日付と時刻（秒 00～59）を `YYYY-MM-DDTHH:MM:SSZ` で記す。空文字列のとき JSON では省略する。EPUB の `dcterms:modified` には指定値を出力し、未指定時には再現可能な基準値 `1980-01-01T00:00:00Z` を用いる。ZIP エントリの日時は指定値にかかわらず同じ基準値とする。

メタデータの初期値は `Untitled` と `ja`。本文やファイル名から書名・言語を推定しない。キャンセルは読み取りの間と解析中に確認する。入力元自体がブロックした場合は呼び出し側でその I/O を解除する必要がある。

両入力形式で、先頭行がちょうど `#!fumiloom` の場合に書誌ヘッダーを読む。各行は `key: value` の形で、値の前後の空白を除く。`title`、`language`、`identifier`、`modified` は各一回、`author` は複数回指定できる。`#!end` だけの行でヘッダーが終わる。未知の項目、重複、不正値、終端の欠落は `malformed-metadata` 警告になる。不正なヘッダーは一括して本文に戻し、その中の注記を解釈しない。ヘッダー内の問題の行に元バイト範囲を付ける。終端のみが欠ける場合は開始行を指す。

`authors` は EPUB の反復する `dc:creator` と HTML の反復する `meta name="author"` に出力する。`identifier` は EPUB の `dc:identifier` と HTML の `dcterms.identifier`、`modified` は HTML の `dcterms.modified` にも格納する。識別子を指定しない場合、IR 0.3・0.4 の EPUB は書名、著者数、原順の著者名、読書順の各章 XHTML、資源順の各画像の小文字十六進 SHA-256 を連結し、その SHA-256 を `sha256:` に続けて格納する。書名・各著者名の UTF-8 の前にはバイト数を十進 ASCII と `:` で記す。著者数も十進 ASCII と `:` で記す。IR 0.1・0.2 の補完識別子は従来どおり単一の本文 XHTML の SHA-256 を使う。HTML と JSON には指定された識別子を出力する。

- `plaintext` は本文行をそのままテキストとして保持する。
- `aozora` は明示範囲のルビ `｜芽《め》` と、末尾の同一文字種の連続を親文字とする暗黙ルビ `青空《あおぞら》` に対応する。混在する親文字は明示する。親文字と読みはいずれも空でなく、一行に収まる。Span は区切り文字も含む。
- 大・中・小見出しは、一行全体の対になった注記（例 `［＃中見出し］雲の庭［＃中見出し終わり］`）、同じ行の直前の本文全体を参照する注記、開始・終了が独立した行にある複数行注記を認識する。複数行の例は `［＃ここから大見出し］` と `［＃ここで大見出し終わり］`。Block の Span は注記を含み、Inline の Span は本文・ルビ・内部の改行を指す。
- その他の閉じた注記は `unknown-annotation`、閉じない注記は `malformed-annotation`、親文字を判別できない読みは `unsupported-ruby`、壊れたルビは `malformed-ruby` の警告と同じ範囲の `unknown` として原文を保持する。

## JSON の例

自作の一行 `｜芽《め》` は UTF-8 で 15 バイトになる。CLI の既定設定で出力する IR JSON は次のデータを表す。

```json
{
  "schemaVersion": "0.3",
  "writingMode": "horizontal",
  "metadata": {"title": "Untitled", "language": "ja"},
  "blocks": [
    {
      "type": "paragraph",
      "inlines": [
        {"type": "ruby", "text": "芽", "reading": "め", "span": {"start": 0, "end": 15}}
      ],
      "span": {"start": 0, "end": 15}
    }
  ],
  "navigation": {"chapters": [{"start": 0, "end": 1}], "toc": []}
}
```

入力記法の出典は青空文庫の公開注記仕様、文字集合の出典は W3C XML 1.0 第 5 版。利用範囲と来歴は [SOURCES.md](SOURCES.md) を参照。
