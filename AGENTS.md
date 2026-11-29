# AGENTS.md

## Goal

FumiLoom は、公開仕様から独立実装する Go 製の注記付き文書変換エンジン。正しさ、原文情報の保持、再現性、権利の来歴、安全性を優先する。既存 GPL ソフトウェアの移植・改変・構造の転写を目的としない。

## Before working

1. README、docs/VISION.md、docs/REQUIREMENTS.md、docs/ARCHITECTURE.md、docs/CLEANROOM.md、docs/M0_BACKLOG.md、該当 ADR を読む。
2. 現在の Issue、ブランチ、作業ツリー、既存テストを確認する。計画と実装済み機能を区別する。
3. 作業範囲、前提、受入条件を明確にし、依存する設計タスクを先に解消する。
4. 参照する仕様・依存関係・データの出典と利用条件を docs/SOURCES.md 等に記録する。

## Independent implementation boundary

- AozoraEpub3 のソース、派生コード、変換テーブル、テンプレート、テスト、実装要約を取得・参照・転写しない。検索や MCP、共有 RAG/メモリ経由でも禁止。対象実装を翻訳させるプロンプトも禁止。
- 公開規格、独立した仕様書、権利を確認したデータ、自作テストを使用する。元製品のブラックボックス比較は実装環境から分離し、必要最小限の機能的観測結果のみレビュー後に共有する。
- 混入の疑いがあれば該当コード・成果物の利用を止め、Issue または非公開レビューに記録し、maintainer の判断を仰ぐ。単に名称を変える、別言語へ翻訳する等で解消しない。
- AI の学習由来の再現可能性は残余リスク。AI の出力を無条件に信頼しない。

## Architecture and implementation

- Reader / Parser は出力形式を知らない。Writer は入力固有構文を解釈しない。Transform は明示的な設定に従う。
- 文書 IR、原文位置、診断、未知注記、情報欠落を一貫して扱う。
- 小さい Go パッケージ、標準ライブラリ優先、明示的エラー処理、context.Context による中断。新依存は理由とライセンスを記録する。
- 公開 API は小さく保ち、安定化まで互換性を約束しない。巨大な万能 AST や未使用のプラグイン基盤を先行実装しない。
- ネットワークは既定で使用しない。入力を信用しない。任意ファイルの読み書き、外部取得、スクリプト実行を注記から発生させない。
- 未知の注記を黙って捨てない。strict/lenient の契約は docs/CLI.md と docs/REQUIREMENTS.md に従う。
- 仕様変更・破壊的変更・新規外部サービスは ADR または Issue で理由と影響を明示する。

## Work loop

Plan → implement minimal change → deterministic tests → inspect diff → update docs/provenance → report.

- 実装と同時に正常系・異常系・境界値のテストを追加。fixture は自作または利用許諾が確認されたもののみ。
- Go 基盤ができたら gofmt、go vet ./...、go test ./...、可能なら go test -race ./... を実行する。Fuzz、EPUBCheck、ライセンス、脆弱性検査は該当段階で追加。
- 実行していないチェックを成功と報告しない。CI が未設定なら未設定と明記。AI レビューは補助であり合否の根拠を決定論的テストに置く。
- 関連しない変更、履歴の書換え、他者の作業の上書き、秘密情報の収集・記録を行わない。PR には変更内容、根拠、検証結果、未解決リスクを記載する。
- 公開リリース、依存関係の例外承認、クリーンルーム判定は maintainer の承認に従う。

## Completion

Issue の受入条件を満たし、関連文書・テスト・来歴を更新し、差分と失敗・未実施事項を報告した時点で完了。タスクを勝手に拡張しない。

## M1 regression gates

- 出力・診断の Span は指定文字コードの原入力バイトを指す。デコード後 UTF-8 の位置をそのまま使わない。
- 文字対応表の出典・版・ライセンス・ハッシュ・生成手順は docs/encoding.md で照合する。別表への変更は両文字コードの差異と未定義領域をテストする。
- 書籍の変換を変更したら scripts/verify.sh と python3 scripts/m1_verify.py を実行する。期待値は原稿と仕様から独立して定める。

## M2 regression gates

組版・画像・ナビゲーションを変更したら M0/M1 のゲートに加えて `python3 scripts/m2_verify.py` を実行する。表示に影響する変更は利用可能なブラウザで `scripts/m2_render.py` の実測も確認する。原稿のパスを Parser から開かず、画像のアクセス境界と出力保護を維持する。

## M3 regression gates

高度注記の変更時は M0〜M2 に加えて `python3 scripts/m3_verify.py` を実行する。公式 Unicode データの改版は個別に出典・権利・ハッシュを確認し、境界試験と再生成を検証する。複合ノードの文字、原注記位置、外字の解決来歴を独立期待値で照合し、配置変更は実表示で確かめる。

## M4 regression gates

Reader・Writer の追加や変更時は形式登録・能力行列・CLI と Go API の整合を確認し、M0〜M3 のゲートに加えて `python3 scripts/m4_verify.py` を実行する。JSON の保存原位置と転送時のバイト位置を混同しない。アーカイブをホストへ一括展開しない。変換経路のネットワーク境界は macOS または Linux で `python3 scripts/m4_offline.py` を実行して確認する。

## M5 quality gates

性能変更は固定 M4 と同一入力・設定で比較し、診断・原位置・成果物を照合する。バッチの状態遷移とキャンセル・競合を race で試験する。実書籍本文と個人データをコミットせず、権利・ハッシュ・集計だけを記録する。配布候補はクリーンなソースから再生成し、対象ごとの実行証跡とチェックサムを確認する。公開・署名は maintainer の別承認を要する。

## M6 quality gates

サービス入口に変換ロジックを追加せず、Application Service と Core を再利用する。ネットワークの待受はループバックに限定し、認証情報と原稿をログや試験証跡に含めない。変更した入口を実クライアントで試し、同じ設定の成果物と原位置付き診断を照合する。公開リリース・署名・公証は maintainer の別承認が必要。
