# Canonical Document IR

M1 の実装は Go の `document` パッケージにある。Reader は文書と診断を別々に返す。Writer は共通の `(*Document).Validate()` で構造と文字を検査できる。Reader が返す JSON の `schemaVersion` は `0.2`。Writer は旧版 `0.1` の文書も受け付ける。API と JSON の互換性は暫定。

## 型と検証

| 型 | フィールドと契約 |
| --- | --- |
| Document | `schemaVersion`, `metadata`, 原文順の `blocks` |
| Metadata | `title` は空白以外の文字を含む。任意の `authors` は原順の著者名配列、`identifier` は出版物の識別子。各著者名と指定した識別子は空白以外の文字を含む。`language` の対応範囲は英字 2～3 字の言語と、省略可能なハイフン＋英字 2 字の地域（例 `ja`、`en-US`）。任意の `modified` は出版物の最終更新日時を UTC の秒単位で指定する（例 `2026-11-28T08:30:00Z`）。 |
| Block | `type` は `paragraph` または `heading`。見出しの `level` は大・中・小に対応する 1・2・3。省略時は 1 として描画する。`inlines` は原文順の配列。`span` はブロック全体の位置。 |
| Inline | `text` は空でない文字列。`type: text` は本文、`type: unknown` は未対応または不正な記法の原文。`type: ruby` は親文字を `text` に、空でない読みを `reading` に持つ。`type: break` の `text` は LF 一文字で、見出し内の改行を表す。HTML/XHTML は `br` にする。ルビ以外では `reading` を省略する。 |
| Span | `start` を含み `end` を含まない元入力のバイト位置。先頭は 0。 |
| Diagnostic | `code`, `severity`, `message`, `span`。Reader の回復可能な診断は `severity: warning`。 |

空文書の `blocks`、空段落の `inlines` は `[]` とする。`null` 配列、空の見出し、逆順または重なった兄弟、親の範囲から外れた子、不明な型は検証エラーとなる。Inline の長さは 1 バイト以上とする。本文・メタデータに無効な UTF-8 や XML 1.0 の Char に含まれない文字がある場合もエラーとなる。

元入力長、デコード後の UTF-8 長、Span の終端はそれぞれ最大 8 MiB。Block と Inline は合計 100,000 個まで。Reader は追加の前に個数を検査する。ライブラリ利用者が生成した IR も、本文と読みのバイト数合計、およびメタデータのバイト数合計をそれぞれ 8 MiB までに制限する。著者名は最大 100,000 件。これらの違反は `errors.Is(err, document.ErrInvalid)` で判別できる。

## Reader と原文位置

`reader.Read(ctx, r, format)` は UTF-8 の入力を受け取る。`reader.ReadEncoded(ctx, r, format, encoding)` で `utf-8`、`shift_jis`、`cp932` を選べる。成功時は `*document.Document` と診断を返す。位置は入力文字コードで数えた元バイト範囲となる。先頭の UTF-8 BOM 一つを読み飛ばすが、位置は BOM を含む入力で数える。通常の段落は LF、CRLF、CR のいずれでも一行を一ブロックにする。改行バイトはブロック範囲から除く。途中の空行は空段落とし、終端の改行だけで追加の段落を作らない。空ファイルと BOM だけの入力は空文書になる。空白のトリミングや Unicode 正規化は行わない。

`modified` は年 0001～9999 の有効な日付と時刻（秒 00～59）を `YYYY-MM-DDTHH:MM:SSZ` で記す。空文字列のとき JSON では省略する。EPUB の `dcterms:modified` には指定値を出力し、未指定時には再現可能な基準値 `1980-01-01T00:00:00Z` を用いる。ZIP エントリの日時は指定値にかかわらず同じ基準値とする。

メタデータの初期値は `Untitled` と `ja`。本文やファイル名から書名・言語を推定しない。キャンセルは読み取りの間と解析中に確認する。入力元自体がブロックした場合は呼び出し側でその I/O を解除する必要がある。

両入力形式で、先頭行がちょうど `#!fumiloom` の場合に書誌ヘッダーを読む。各行は `key: value` の形で、値の前後の空白を除く。`title`、`language`、`identifier`、`modified` は各一回、`author` は複数回指定できる。`#!end` だけの行でヘッダーが終わる。未知の項目、重複、不正値、終端の欠落は `malformed-metadata` 警告になる。不正なヘッダーは一括して本文に戻し、その中の注記を解釈しない。ヘッダー内の問題の行に元バイト範囲を付ける。終端のみが欠ける場合は開始行を指す。

`authors` は EPUB の反復する `dc:creator` と HTML の反復する `meta name="author"` に出力する。`identifier` は EPUB の `dc:identifier` と HTML の `dcterms.identifier`、`modified` は HTML の `dcterms.modified` にも格納する。識別子を指定しない場合、EPUB は本文 XHTML の SHA-256 から決定論的に補う。HTML と JSON には指定された識別子を出力する。

- `plaintext` は本文行をそのままテキストとして保持する。
- `aozora` は明示範囲のルビ `｜芽《め》` と、末尾の同一文字種の連続を親文字とする暗黙ルビ `青空《あおぞら》` に対応する。混在する親文字は明示する。親文字と読みはいずれも空でなく、一行に収まる。Span は区切り文字も含む。
- 大・中・小見出しは、一行全体の対になった注記（例 `［＃中見出し］雲の庭［＃中見出し終わり］`）、同じ行の直前の本文全体を参照する注記、開始・終了が独立した行にある複数行注記を認識する。複数行の例は `［＃ここから大見出し］` と `［＃ここで大見出し終わり］`。Block の Span は注記を含み、Inline の Span は本文・ルビ・内部の改行を指す。
- その他の閉じた注記は `unknown-annotation`、閉じない注記は `malformed-annotation`、親文字を判別できない読みは `unsupported-ruby`、壊れたルビは `malformed-ruby` の警告と同じ範囲の `unknown` として原文を保持する。

## JSON の例

自作の一行 `｜芽《め》` は UTF-8 で 15 バイトになる。IR JSON は次のデータを表す。

```json
{
  "schemaVersion": "0.2",
  "metadata": {"title": "Untitled", "language": "ja"},
  "blocks": [
    {
      "type": "paragraph",
      "inlines": [
        {"type": "ruby", "text": "芽", "reading": "め", "span": {"start": 0, "end": 15}}
      ],
      "span": {"start": 0, "end": 15}
    }
  ]
}
```

入力記法の出典は青空文庫の公開注記仕様、文字集合の出典は W3C XML 1.0 第 5 版。利用範囲と来歴は [SOURCES.md](SOURCES.md) を参照。
