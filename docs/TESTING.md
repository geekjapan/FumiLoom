# Testing and Quality Gates

**Status: plan; no CI or tests are implemented yet.**

## Strategy

| Layer | Coverage |
| --- | --- |
| Unit | Decoder、lexer/parser、IR validator、transform、writer、診断 |
| Golden | 自作の最小原稿 → 期待 IR/HTML/診断。出力の意味や構造を比較 |
| Integration | Reader → IR → Transform → multiple Writers、CLI の終了コード |
| Conformance | EPUBCheck と EPUB の ZIP/XML/manifest/nav/spine 等の検証 |
| Compatibility | 必要時、独立したブラックボックス比較。バイナリ一致ではなく意味的な結果 |
| Fuzz | parser、文字コード、ネスト、未知注記、ZIP リソース、HTML/XML escaping |
| Security | 不正パス、外部参照、巨大入力、ZIP Bomb、埋込みスクリプト、キャンセル、出力失敗 |
| Reproducibility | 入力・設定・ツール版を固定し、同一成果物のハッシュ比較 |
| Performance | ベンチマーク、メモリ使用量、大きな文書とバッチ処理 |
| Supply chain | 依存ライセンス、SBOM、脆弱性検査、来歴レビュー |

## Initial cases

- 自作 UTF-8 原稿、空ファイル、BOM、CRLF、複数段落、見出し、単純ルビ。
- ルビの空/未閉鎖/過剰ネスト、未知注記、未知文字、不正な文字コード。
- 位置情報が原文を指すこと、strict/通常モードの差、出力形式能力差の診断。
- IR から EPUB/HTML/JSON へ出力し、テキスト・ルビの意味を比較。
- 出力先の既存ファイル保護、失敗時の部分ファイル、許可 root 逸脱、危険なマークアップのエスケープ。
- 同一入力・同一設定の再変換。日時や識別子などの変動を特定・制御。

テストデータは自作または権利確認済み。元 GPL 実装のテスト、テンプレート、変換出力をそのまま golden として取り込まない。

## CI plan

Go 基盤確立後に段階的に導入する。

- gofmt の差分確認、go vet ./...、go test ./...、go test -race ./...
- staticcheck、Go native fuzzing（PR は短時間、長時間は別ジョブを検討）
- govulncheck、依存ライセンス検査、必要に応じ ScanCode/SBOM
- EPUBCheck（版を固定）、出力の適合性・再現性テスト
- 最小権限の GitHub Actions、アクションやツール版の固定、主要 OS の matrix

M0 は最低限 gofmt/vet/unit と vertical slice の再現可能な実行。EPUB 出力導入時は EPUBCheck を必須にする方針。実行環境や検証器が未導入の場合、検証未実施と明記し適合性を主張しない。性能閾値と fuzz 時間は測定・コストに基づいて決定する。

## Definition of done

対象要求と受入条件に対応するテスト、回帰防止、異常系、診断、出典更新。コマンド・版・結果を PR に記録。AI によるレビューだけで合格としない。重大な未解決リスクや独立性の疑義があれば公開リリースを止める。
