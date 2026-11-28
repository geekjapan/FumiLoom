# Requirements

M0 の必須範囲は UTF-8、二つの Reader モード、段落・明示ルビ・一行中見出し、位置付き警告、三形式の出力、strict、CLI と共通ライブラリ。M1 以降の優先順は ROADMAP に従う。

## Functional requirements

| ID | Requirement | Target |
| --- | --- | --- |
| FR-01 | UTF-8 入力、BOM・改行処理、文字化けを黙って置換しない | M0/M1 |
| FR-02 | Shift_JIS 系入力（CP932 との差も明示）、明示的文字コード指定 | M1 |
| FR-03 | plain text / aozora を Reader として分離、入力を明示指定 | M0/M1 |
| FR-04 | 段落、見出し、テキスト、ルビ、基本メタデータを IR に格納 | M0/M1 |
| FR-05 | 未対応注記・不正構文の原文、位置、診断を保持 | M0/M1 |
| FR-06 | Reader と Writer を共通 IR 経由で接続 | M0 |
| FR-07 | EPUB 3、HTML、IR JSON の最小出力 | M0/M1 |
| FR-08 | 正規化、構造補完、目次生成等の変換を明示的パスとして構成 | M1/M2 |
| FR-09 | 縦書き、字下げ、傍点、縦中横、画像、改ページ、目次 | M2 |
| FR-10 | 外字、IVS、割り注、訓点、複合注記・標準注記の拡充 | M3 |
| FR-11 | Markdown 等の追加 Reader と追加 Writer、ZIP 入力 | M4 以降（必要に応じ前倒し） |
| FR-12 | convert / inspect / validate、strict mode | M0/M1 |
| FR-13 | 入力形式と出力形式の能力差を診断し、代替・保持・拒否を設定可能 | M1/M2 |
| FR-14 | 書名、著者、言語、識別子等のメタデータと必要項目の補完方針 | M1 |
| FR-15 | 複数文書のバッチ処理・並列処理 | M5 |

## Non-functional requirements

| ID | Requirement | Acceptance direction |
| --- | --- | --- |
| NFR-01 | Format independence | Reader は Writer に依存せず、Writer は入力記法を直接解析しない |
| NFR-02 | Loss-aware conversion | 未対応注記と出力不能情報が機械可読診断で追跡可能 |
| NFR-03 | Determinism | 同じ入力・設定・ツール版で同じ出力を目指す。ZIP 順序・時刻、識別子、マップ順序等を制御 |
| NFR-04 | Offline first | 変換に外部ネットワークを要求しない |
| NFR-05 | Safety | 信頼できない入力の制限、パス境界、エスケープ、外部リソース拒否、キャンセル |
| NFR-06 | Portability | Go の CLI/ライブラリ、主要 OS でのテスト・配布を目指す |
| NFR-07 | Maintainability | 小さいパッケージ、明示的契約、ADR、依存最小化 |
| NFR-08 | Licensing | MIT での独立実装、各素材・依存の来歴とライセンスを記録 |
| NFR-09 | Testability | 単体・適合性・異常系・Fuzz・再現性試験、診断 ID |
| NFR-10 | Performance | 大量文書処理とメモリ上限を計測。初期は正しさ優先、具体目標は測定後に設定 |

## Diagnostics and policy

- Error: 解析不能、構造破損、セキュリティ制約違反、書き込み失敗等。出力成功として扱わない。
- Warning: 未対応注記、回復可能な構文異常、意味・組版の欠落等。通常モードでは原文の可視化または安全な代替を明示して続行可能。
- Info: 補完等の追跡に必要な情報。
- strict は Warning を失敗として扱う。安全上の Error は常に失敗。具体的な診断コードと終了コードは CLI 仕様を参照。

## Security acceptance

ZIP 展開を実装する場合は総展開サイズ、エントリ数、ネスト、パス逸脱を制限。画像・フォントのサイズと種類、注記の深さ・長さも制限。出力先を明示的に管理し、既存ファイルの上書きは明示許可。HTML/XHTML/XML を安全に生成し、任意 URL や生のスクリプトを注記から実行しない。

## 受入試験と次段階

| 要求 | M0 の検証 |
| --- | --- |
| FR-01/03/04/05、NFR-02/05 | reader と document の単体試験。BOM、改行、未知・壊れた記法、原文バイト範囲、無効 UTF-8、サイズ上限 |
| FR-06/07/12、NFR-01/03/04 | 共通 Convert のテスト、CLI の三形式の意味・バイト比較、EPUBCheck |
| FR-13/14 の M0 部分 | 更新日時を指定する場合の HTML の損失警告・strict、EPUB への格納、未指定の書名と言語の補完。詳細は ADR 0002 |
| NFR-05/06/07/08/09 | CLI の出力保護、エスケープ、キャンセル、race、fuzz、外部 module 不在の検査、出典記録。macOS と Linux が M0 の検証対象 |

FR-02、FR-08～11、FR-15、汎用の出力能力交渉、書誌情報の入力と推定は後続段階。NFR-10 は M0 ではバイト・ノード数を制限し、実書籍での性能目標を保留する。
