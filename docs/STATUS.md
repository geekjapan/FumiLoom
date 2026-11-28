# M1 Minimum Viable Converter

Goal は M0 の変換経路を小規模書籍に拡張し、3 文字コード × 3 出力の実変換、EPUBCheck、最終コミットの CI で受入確認すること。

- 基点は af18041。origin/main (ace8e8e) はこのコミットを含まず、検証済み M0 から m1/minimum-viable-converter を作成した。
- 完了した準備は全設計文書・ADR・M0 検証記録の確認と、GitHub Issues #11–20 の登録。Issue 番号は M1 タスク番号 + 10。
- 進行中は文字コード表と元バイト位置、ルビ・見出し、書誌情報、CLI と書籍試験。検証専用の期待値と Writer の実装を分担する。
- 次の作業は各パッケージの検証、共通経路での統合、独立レビュー、修正、CI と Issue 照合。
- M0 の実績は [検証記録](verification/M0.md)。M1 の受入条件は [バックログ](M1_BACKLOG.md)。
