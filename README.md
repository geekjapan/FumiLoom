# FumiLoom

**Weaving text into books.**

A format-agnostic document transformation engine for annotated text and digital publishing, written in Go.

FumiLoom は、注記付きテキストを解析・構造化し、文書の意味と組版上の意図を保ちながら電子出版向け形式へ変換するためのGo ライブラリおよび CLI です。青空文庫形式や EPUB は最初の対応形式であり、プロジェクトの境界ではありません。

## Status

正式版 `0.1.1` は Linux・macOS・Windows 向けの ZIP で配布します。[ダウンロード](https://github.com/geekjapan/FumiLoom/releases/tag/v0.1.1)・[インストール手順](docs/DISTRIBUTION.md)・[リリースノート](docs/RELEASE_NOTES.md)

FumiLoom は UTF-8、Shift_JIS、Windows CP932 の原稿を読み、書誌情報、段落、明示・暗黙ルビ、単一行・複数行見出しを EPUB 3.3、HTML、IR JSON に変換します。未知注記は元バイト位置とともに保持します。strict モードでは警告がある原稿の出力を確定しません。

M2 は縦書き・横書き、縦中横、傍点、太字、字下げ、字上げ、地付き、ページ区切りに対応します。大見出しで章を分け、階層目次を生成します。挿絵には利用者が許可したディレクトリの PNG・JPEG を使えます。

```sh
go build -o fumiloom ./cmd/fumiloom
./fumiloom convert testdata/lantern.txt --from aozora --to epub -o lantern.epub
./fumiloom convert testdata/m2/book.txt --from aozora --to epub --writing-mode vertical --resource-root testdata/m2 -o illustrated.epub
./fumiloom inspect testdata/lantern.txt --from aozora
./fumiloom convert manuscript.txt --from aozora --encoding cp932 --to epub --title "灯台日誌" --author "記録係" --strict -o book.epub
```

書誌を原稿内で指定する方法は [IR 仕様](docs/DOCUMENT_IR.md)、符号化の差と同梱データの利用条件は [入力文字コード](docs/encoding.md)、品質ゲートは [検証手順](docs/TESTING.md) を参照してください。

M3 は外字・IVS、装飾を含むルビ、割り注、訓点、複数ノードの縦中横を扱います。未解決の外字には原注記と位置付き診断を残します。[対応記法](docs/ADVANCED_ANNOTATIONS.md)・[外字マップ](docs/GAIJI.md)

青空文庫の Web 小説で前後書き・柱・区切り線を扱い、EPUB 表紙を指定するには `--web-novel` を使います。[対応表と CLI 例](docs/WEB_NOVEL.md)

## 対応形式

入力は青空文庫、プレーンテキスト、Markdown、HTML、XHTML、IR JSON、ZIP 原稿、CBZ 画像書籍。出力は EPUB、HTML、IR JSON、Markdown、TXT です。各形式の保持範囲と代替表現は [能力行列](docs/FORMATS.md) に記載しています。

```sh
fumiloom formats
fumiloom convert notes.md --from markdown --to epub -o notes.epub
fumiloom convert archive.zip --from zip --entry notes.md --entry-format markdown --encoding utf-8 --to html -o notes.html
```

## 大量変換と配布

既存の出力ディレクトリを指定すると、複数原稿を有界並列で変換できます。ジョブごとの診断と終了状態は JSON で取得できます。

```sh
mkdir converted
fumiloom batch --output-dir converted --to epub --jobs 2 notes.md chapter.html
fumiloom version
```

候補の性能、実書籍での変換結果、対応環境と残余リスクは [M5 受入記録](docs/verification/M5.md)、正式公開前の確認事項は [リリースチェックリスト](docs/RELEASE_CHECKLIST.md) に記録します。

## Studio・REST・MCP

```sh
fumiloom studio --token-file ./studio.token
fumiloom serve --token-file ./server.token
fumiloom mcp --input-root ./manuscripts --output-root ./artifacts
```

Studio は起動時に表示されるループバック URL をブラウザで開き、トークンを入力して使います。トークンファイルは自分だけアクセスできるディレクトリに置きます。[Studio 操作](docs/STUDIO.md)・[MCP](docs/MCP.md)・[M6 受入条件](docs/M6_BACKLOG.md)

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

## CLI

原稿の入力形式と出力形式を明示します。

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
| [CLI](docs/CLI.md) | CLI 契約 |
| [Roadmap](docs/ROADMAP.md) | M0–M6 |
| [M5 Backlog](docs/M5_BACKLOG.md) | 大量変換、性能・資源、実書籍、供給網と配布候補 |
| [M4 Backlog](docs/M4_BACKLOG.md) | 形式間変換の受入条件と [検証証跡](docs/verification/M4.md) |
| [M3 Backlog](docs/M3_BACKLOG.md) | 高度注記の受入条件と [検証記録](docs/verification/M3.md) |
| [M2 Backlog](docs/M2_BACKLOG.md) | 日本語出版の受入条件と [検証記録](docs/verification/M2.md) |
| [M1 Backlog](docs/M1_BACKLOG.md) | 書籍制作の受入条件 |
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
