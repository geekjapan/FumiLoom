# Canonical Document IR

M0 の実装は Go の `document` パッケージにある。Reader は文書と診断を別々に返す。Writer は共通の `(*Document).Validate()` で構造と文字を検査できる。JSON の `schemaVersion` は `0.1`。API と JSON の互換性は暫定。

## 型と検証

| 型 | フィールドと契約 |
| --- | --- |
| Document | `schemaVersion`, `metadata`, 原文順の `blocks` |
| Metadata | `title` は空白以外の文字を含む。`language` の M0 対応範囲は英字 2～3 字の言語と、省略可能なハイフン＋英字 2 字の地域（例 `ja`、`en-US`）。任意の `modified` は出版物の最終更新日時を UTC の秒単位で指定する（例 `2026-11-28T08:30:00Z`）。 |
| Block | `type` は `paragraph` または `heading`。`inlines` は原文順の配列。`span` はブロック全体の位置。 |
| Inline | `text` は空でない文字列。`type: text` は本文、`type: unknown` は未対応または不正な記法の原文。`type: ruby` は親文字を `text` に、空でない読みを `reading` に持つ。他の種別では `reading` を省略する。 |
| Span | `start` を含み `end` を含まない元入力のバイト位置。先頭は 0。 |
| Diagnostic | `code`, `severity`, `message`, `span`。Reader の回復可能な診断は `severity: warning`。 |

空文書の `blocks`、空段落の `inlines` は `[]` とする。`null` 配列、空の見出し、逆順または重なった兄弟、親の範囲から外れた子、不明な型は検証エラーとなる。Inline の長さは 1 バイト以上とする。本文・メタデータに無効な UTF-8 や XML 1.0 の Char に含まれない文字がある場合もエラーとなる。

入力長と Span の終端は最大 8 MiB。Block と Inline は合計 100,000 個まで。Reader は追加の前に個数を検査する。ライブラリ利用者が生成した IR も、本文と読みのバイト数合計、およびメタデータのバイト数合計をそれぞれ 8 MiB までに制限する。これらの違反は `errors.Is(err, document.ErrInvalid)` で判別できる。

## Reader と原文位置

`reader.Read(ctx, r, format)` は UTF-8 の `io.Reader` を受け取り、成功時に `*document.Document` と原文順の診断を返す。先頭の UTF-8 BOM 一つを読み飛ばすが、位置は BOM を含む入力で数える。LF、CRLF、CR のいずれでも一行を一ブロックにする。改行バイトはブロック範囲から除く。途中の空行は空段落とし、終端の改行だけで追加の段落を作らない。空ファイルと BOM だけの入力は空文書になる。空白のトリミングや Unicode 正規化は行わない。

`modified` は年 0001～9999 の有効な日付と時刻（秒 00～59）を `YYYY-MM-DDTHH:MM:SSZ` で記す。空文字列のとき JSON では省略する。EPUB の `dcterms:modified` には指定値を出力し、未指定時には再現可能な基準値 `1980-01-01T00:00:00Z` を用いる。ZIP エントリの日時は指定値にかかわらず同じ基準値とする。

メタデータの初期値は `Untitled` と `ja`。本文やファイル名から書名・言語を推定しない。キャンセルは読み取りの間と解析中に確認する。入力元自体がブロックした場合は呼び出し側でその I/O を解除する必要がある。

- `plaintext` は行をそのままテキストとして保持する。
- `aozora` は明示範囲のルビ `｜芽《め》` に対応する。親文字と読みはいずれも空でなく、一行に収まる。ルビの Span は区切り文字も含む。
- 行全体が `［＃中見出し］雲の庭［＃中見出し終わり］` の形で、中身が空でなく、別の `［＃` 注記を含まなければ見出しにする。中身には明示範囲のルビを使える。Block の Span は注記を含み、Inline の Span は見出し本文を指す。
- その他の `［＃…］` は `unknown-annotation`、行内で閉じない注記は `malformed-annotation` として原文を保持する。明示範囲がない `《…》` は `unsupported-ruby`、親文字・読みの欠落や入れ子など不正な明示ルビは `malformed-ruby` となる。Reader は警告と同じ範囲の `unknown` を返す。

## JSON の例

自作の一行 `｜芽《め》` は UTF-8 で 15 バイトになる。IR JSON は次のデータを表す。

```json
{
  "schemaVersion": "0.1",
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
