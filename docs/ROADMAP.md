# Roadmap

計画であり、納期や実装済み機能を示すものではない。詳細は Issue と ADR で更新する。

| Milestone | Scope | Exit criteria |
| --- | --- | --- |
| M0 Project Foundation | Vision, requirements, independent implementation, IR, CLI, interfaces, tests, Go CI, minimal vertical slice | 独立実装規約・設計・出典が整い、自作の最小入力から IR を経由して EPUB/HTML/JSON を生成でき、基本検証を通す |
| M1 Minimum Viable Converter | UTF-8/Shift_JIS 系、基本テキスト/青空文庫注記、段落・見出し・ルビ・メタデータ、diagnostics | 小規模な書籍を変換し、EPUBCheck、異常系、strict、再現性を確認 |
| M2 Japanese Publishing | 縦書き、縦中横、傍点、字下げ、目次、画像、改ページ | 対応組版の機能試験、制約・変換損失の診断 |
| M3 Advanced Annotations | 外字・IVS・割り注・訓点・複合注記、標準注記拡充 | 対応表・独立データの来歴、代表的な複合記法を検証 |
| M4 Multi-format Engine | Markdown 等の入力、追加 Writer、ZIP/画像書籍等を必要に応じ検討 | 新しい Reader/Writer を既存 IR で接続、能力差を診断 |
| M5 Production Quality | 性能、大量/並列変換、Fuzz、実機互換、再現可能ビルド、供給網 | 測定された品質とセキュリティのリリースゲート |
| M6 Ecosystem | Studio GUI、Server API、MCP、外部アプリ連携 | Core を再利用し、各インターフェースの安全性を検証 |

M0 の vertical slice は仕様・境界を検証する細い経路であり、M1 で対応範囲を製品として実用化する。M0 から全機能を作り込まない。EPUB 一種類だけに IR を最適化しないため、最初から HTML と JSON を最小限出力する。

PDF、Web 小説入力、全リーダー最適化などは将来候補であり、互換性・権利・安全性・実装負担を踏まえて優先順位を決める。

## M1 への引継ぎ

Shift_JIS と CP932 の差を許諾確認済み資料で定義し、変換前バイト位置を保つ fixture を追加する。暗黙の親文字範囲、複数行見出し、書誌情報を入力規則として確定する。出版更新日時、仮題と言語を実原稿から取得する方針を検討する。未知注記、strict 時の出力保護、三形式の意味比較、EPUBCheck を回帰ゲートとして維持する。Windows のファイル確定・実機表示・大量原稿の計測は未検証。

## M2 への引継ぎ

M1 の IR と原入力位置を土台にし、縦書き、縦中横、傍点、字下げ、画像、改ページ、章別ナビゲーションの意味と組版意図を切り分ける。新たに資源読み込みを導入する前に許可 root・参照形式・サイズ制限を設計する。M1 の書籍試験と性能測定を比較基準に使い、Windows と実機リーダーは独立に検証する。M2 の実装は承認後に開始する。

## M3 への引継ぎ

外字・IVS・割り注・訓点に着手する際は許諾済みの独立資料を選び、元バイト位置と代替表現を先に定義する。複数ノードをまとめる縦中横は、ルビ・太字との組み合わせで一枠を保持できるモデルと実表示試験が必要。現状の範囲外画像、見開き、実機の禁則・ページ位置は個別の互換性課題として追跡する。回帰基準は [M2 の書籍・表示記録](verification/M2.md)。
