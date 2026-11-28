# ADR 0001: IR-centered, independent document conversion

- Status: Proposed (initial baseline)
- Date: 2026-11-28

## Context

FumiLoom の目的は、青空文庫や EPUB に限定されない注記付き文書の電子出版向け変換。直接移植は元実装の設計・ライセンスへの依存を生む。個別の Reader→Writer 直結方式は対応形式の増加に伴い実装が重複する。

## Decision

Go で公開仕様を起点とした独立実装を進める。共通 Document IR を中核とし、Reader、Transform、Writer を分離する。CLI とライブラリは同じ変換経路を使う。M0 で EPUB/HTML/JSON の最小 vertical slice を通し、設計を検証する。MIT を自作成果物の基本ライセンスとする。第三者データ等の権利は個別管理する。

## Alternatives

- Java 実装の直接的な Go 移植: 互換性の再現には有利だが、元の著作権・設計に依存する。
- 形式別の直接変換: 初期実装は単純だが、形式増加時に変換ロジックが重複しやすい。
- 初期から完全汎用な巨大 IR: 将来拡張性を期待できるが、未検証の抽象化と開発負担が増える。

## Consequences

IR の設計・バージョニング、原文位置、未知注記、出力能力差の診断が必要。完全可逆性は保証しない。初期は小さい型と静的アダプターを採用し、実際の対応要求に沿って拡張する。独立性の証跡・ライセンス・安全性を開発品質の一部とする。
