# FumiLoom

**Weaving text into books.**

A format-agnostic document transformation engine for annotated text and digital publishing, planned in Go.

FumiLoom は、注記付きテキストを解析・構造化し、文書の意味と組版上の意図を保ちながら電子出版向け形式へ変換するためのライブラリおよび CLI を目指す OSS プロジェクトです。青空文庫形式や EPUB は最初の対応形式であり、プロジェクトの境界ではありません。

## Status

**M0: Project Foundation — 設計・計画段階。** 現時点では変換エンジンは未実装です。以下は目標であり、動作する機能の一覧ではありません。

## Design

- Format-agnostic canonical document IR
- 日本語組版（ルビ、縦書き、外字、傍点、縦中横等）を第一級の構造として扱う
- Go ネイティブのライブラリと CLI、オフライン動作
- Reader → Document IR → Transform → Writer の独立したパイプライン
- 未対応注記と原文位置を保持し、変換時の情報欠落を診断
- 決定論的で安全な変換、独立実装、MIT License

```mermaid
flowchart LR
  A[Annotated text] --> B[Reader / Parser]
  B --> C[Document IR]
  C --> D[Transforms]
  D --> E[Writer / Packager]
  E --> F[EPUB / HTML / JSON / future formats]
```

## Planned CLI

以下は設計上の例（未実装）。

```sh
fumiloom convert novel.txt --from aozora --to epub -o novel.epub
fumiloom convert novel.txt --from aozora --to html -o novel.html
fumiloom inspect novel.txt --from aozora --format json
fumiloom validate novel.txt --from aozora
fumiloom convert novel.txt --from aozora --to epub --strict -o novel.epub
```

## Development documents

| Document | Purpose |
| --- | --- |
| [Vision](docs/VISION.md) | 目的・スコープ |
| [Requirements](docs/REQUIREMENTS.md) | 機能・非機能要求 |
| [Architecture](docs/ARCHITECTURE.md) | 基本設計・パッケージ構成 |
| [Document IR](docs/DOCUMENT_IR.md) | 中間表現の初期設計 |
| [CLI](docs/CLI.md) | CLI 契約案 |
| [Roadmap](docs/ROADMAP.md) | M0–M6 |
| [M0 Backlog](docs/M0_BACKLOG.md) | 初期タスク・受入条件 |
| [Independent implementation](docs/CLEANROOM.md) | 独立実装・権利管理 |
| [Sources](docs/SOURCES.md) | 参照仕様・データの来歴 |
| [Testing](docs/TESTING.md) | 品質保証・CI |
| [ADR](docs/adr/0001-ir-centered-architecture.md) | 設計判断 |
| [Agent instructions](AGENTS.md) | AI エージェント向け |
| [Contributing](CONTRIBUTING.md) | 開発参加 |
| [Security](SECURITY.md) | セキュリティ |

## License

[MIT](LICENSE). FumiLoom is intended to be an independent implementation based on public specifications, not a source-code port or derivative of AozoraEpub3. Third-party resources and dependencies must be evaluated individually; the MIT license does not automatically cover them.
