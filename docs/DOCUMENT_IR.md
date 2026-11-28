# Canonical Document IR

**Status: initial contract proposal — M0-05 で詳細を確定する。**

IR は FumiLoom の中核。入力形式から独立した意味構造と組版意図を区別し、出力形式の表現力不足を診断可能にする。HTML DOM や EPUB の構造をそのまま共通モデルにしない。

## Candidate model

| Entity | Responsibilities |
| --- | --- |
| Document | schema version, Metadata, ordered Blocks, Resources |
| Metadata | title, authors, language, identifiers, optional provenance |
| Block | Paragraph, Heading, Section, ImageBlock, PageBreak 等 |
| Inline | Text, Ruby, Emphasis, InlineImage, Gaiji, UnknownAnnotation 等 |
| Layout | writing mode, indentation, emphasis marks, tate-chu-yoko 等の組版意図 |
| Resource | logical ID, media type, metadata, safe resolver reference |
| SourceSpan | source ID, start/end position, original notation as needed |
| Diagnostic | code, severity, message, optional span, context |

M0 の最小モデルは Document、Metadata、Paragraph、Heading、Text、Ruby、UnknownAnnotation、SourceSpan、Diagnostic を候補とする。他の型は対応仕様とともに増やす。文書モデルを無制限に拡張することを避ける。

## Invariants

- Block と Inline の許容される親子関係を明示し、順序を保存する。
- Ruby の base と reading を分離し、範囲や対応関係を曖昧にしない。未対応の複合ルビは診断する。
- 意味構造と組版指定を分け、特定 Writer の CSS/タグを標準 IR に持ち込まない。
- 未知注記は原文と SourceSpan を保持。安全に出力できない場合は診断して代替・保持・失敗の方針を適用する。
- Resource は ID で参照し、解決は認可された resolver に限定。絶対パス・外部 URL を暗黙にアクセスしない。
- 変換後のノードでも元の出典への追跡が可能。複数範囲や合成ノードは必要になった段階で表現する。
- JSON は種別を判別できる明示的なタグと schema version を持つ。順序・null/empty の契約を定義する。安定化前は experimental。
- 不正な IR は Writer 前の検証で拒否する。

## Source mapping

原文バイト範囲（開始 inclusive / 終了 exclusive）、行・列を候補とする。UTF-8 と Shift_JIS/CP932 のデコードを経ても原入力へ対応できるようにする。列の単位（Unicode scalar 等）、BOM、CRLF、無効バイト、合成ノードの扱いは M0-05 で決める。元データを常時全文複製することは要求しない。

## Example (illustrative; not a stable schema)

```json
{
  "schemaVersion": "0.1-draft",
  "metadata": {"title": "試作", "language": "ja"},
  "blocks": [
    {
      "type": "paragraph",
      "inlines": [
        {"type": "ruby", "base": "星", "reading": "ほし"},
        {"type": "text", "text": "が見える。"}
      ]
    }
  ]
}
```

上記は自作の説明例であり、正式な JSON スキーマではない。実装では位置情報・未知注記・診断を含む。テスト例を使って設計を検証する。

## Decisions to resolve

typed interfaces vs tagged structs、ID/参照、JSON schema version、ノード変換と source map、ルビやレイアウトのネスト、リソースの所有権と寿命、IR validator、診断の格納場所。IR の安定化を急がず、最小 vertical slice で Reader と複数 Writer を通して検証する。
