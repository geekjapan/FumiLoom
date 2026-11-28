# Sources and provenance

初期参照候補。ここに挙げた URL の掲載は、資料やデータをそのまま再配布してよいという認定ではない。実装に使う版、参照日、適用箇所、利用条件を各タスクで確認し記録する。現時点では下記資料の特定版の詳細な権利確認や適合性検証は未実施。

| Source | Intended use | Status |
| --- | --- | --- |
| [青空文庫 注記一覧](https://www.aozora.gr.jp/annotation/) | 入力形式の注記仕様 | candidate |
| [青空文庫 作業マニュアル](https://www.aozora.gr.jp/aozora-manual/index-input.html) | 入力・組版の仕様調査 | candidate |
| [青空文庫 外字注記](https://www.aozora.gr.jp/annotation/external_character.html) | 外字仕様・独立したデータ選定 | candidate; mapping rights to review |
| [W3C EPUB 3.3](https://www.w3.org/TR/epub-33/) | EPUB 出力規格 | candidate |
| [W3C CSS Writing Modes Level 3](https://www.w3.org/TR/css-writing-modes-3/) | 縦書き・組版 | candidate |
| [Unicode Standard](https://www.unicode.org/standard/standard.html) | 文字・異体字・正規化 | candidate; individual data licenses |
| [EPUBCheck](https://www.w3.org/publishing/epubcheck/) | 適合性試験ツール | candidate; pin version |
| [Go standard library](https://pkg.go.dev/std) | Go の基本 I/O・ZIP・XML 等 | candidate |

必要に応じ HTML/XHTML、CSS、XML、ZIP、文字コード、JIS 等の規格・実装資料を追加する。青空文庫本文はテスト素材として当然に使用可能とはみなさず、作品・入力/校訂データ・利用条件を個別確認する。初期 fixture は自作する。

## Excluded implementation

[AozoraEpub3](https://github.com/hmdev/AozoraEpub3) は機能領域の参考元であり、実装・素材の取得先ではない。既存 GPL コードや付属変換テーブル、外字、テンプレート、プリセット、テスト等は流用しない。比較が必要なときは CLEANROOM.md の境界を守る。

## Record template

各外部素材・依存・仕様について以下を記録する。

- ID / Name / URL / publisher
- Version or commit / retrieval date / checksum (where applicable)
- License / notice / applicable terms / rights scope
- Intended use: reference only, dependency, bundled resource, test fixture, etc.
- Derived requirements or paths / reviewer / approval status
- Unresolved constraints / replacement plan

ライセンス未確認の素材は取り込まない。依存のライセンスや第三者素材の権利をルート MIT で一律に上書きしない。
