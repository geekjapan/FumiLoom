# Architecture

**Status: proposed M0 design.**

## Pipeline

```mermaid
flowchart TD
  I[Input source] --> D[Decode]
  D --> P[Reader: lexer / parser]
  P --> R[Canonical Document IR]
  R --> T[Ordered transforms]
  T --> C[Capability and loss validation]
  C --> W[Writer: render / package]
  W --> O[Output]
  D --> X[Diagnostics]
  P --> X
  T --> X
  C --> X
  W --> X
```

- Decoder: 文字コード変換、原文位置の対応、サイズ制限。Unicode 正規化は本文を無条件に変更しない。
- Reader: 入力形式固有の字句解析・構文解析・構造化。出力形式を知らない。未知注記の原文を保持。
- Document IR: 意味構造、組版意図、メタデータ、リソース、位置情報。入力記法や出力 DOM と同一視しない。
- Transform: 順序を明示した純粋な処理を基本とし、正規化、章分割、目次、メタデータ補完等を行う。変更時に出典位置や診断を失わない。
- Capability validation: Writer の対応能力と文書要件を比較。欠落・代替・拒否を診断する。
- Writer/Packager: IR から安全に成果物を生成。EPUB の XHTML、CSS、マニフェスト、ナビゲーション、ZIP 等は writer/epub の責務。
- Orchestration: 設定、I/O、キャンセル、診断集約、出力の確定。CLI とライブラリは同一経路を使う。

## Proposed package layout

```text
FumiLoom/
├── README.md
├── LICENSE
├── AGENTS.md
├── CONTRIBUTING.md
├── SECURITY.md
├── go.mod                       # M0-09
├── cmd/fumiloom/                 # CLI
├── document/                    # canonical IR / validation
├── diagnostic/                  # severity, code, source span
├── reader/
│   ├── aozora/
│   ├── plaintext/
│   └── markdown/                # future
├── transform/
├── writer/
│   ├── epub/
│   ├── html/
│   └── json/
├── internal/                    # decoding, packaging, private helpers
├── testdata/                    # original or rights-cleared fixtures
├── docs/
│   └── adr/
└── .github/workflows/            # M0-09
```

これは配置案。空ディレクトリや未使用パッケージは作成しない。必要に応じルートパッケージに公開変換 API を設け、内部の I/O や実装を internal に閉じる。

## Interface direction

以下は概念的な契約（Go の最終シグネチャではない）。

| Component | Input | Output |
| --- | --- | --- |
| Reader.Read | context, input stream, read options | Document, diagnostics, error |
| Transform.Apply | context, Document, transform options | Document, diagnostics, error |
| Writer.Capabilities | writer configuration | supported document features |
| Writer.Write | context, Document, destination, write options | diagnostics, error |
| Converter.Convert | context, source/destination, configuration | report, error |

- context cancellation、上限値、エラー伝播を統一する。診断と致命的エラーの役割を重複させない。
- リソースは文書内 ID と、アクセス制御された resolver で参照。パーサーが任意パスや URL を直接開かない。
- Writer には安全な出力先・リソースアクセスだけを渡す。ファイル出力の一時ファイルと確定処理は orchestration 側。
- 最小の型・機能から始める。Reader/Writer の登録は初期は静的。動的プラグインは非目標。
- IR JSON のバージョニング、診断コード、決定性を設計する。M0 の型と API は暫定で、互換性は安定化まで保証しない。

## Direction of dependencies

cmd / orchestration → reader, transform, writer → document, diagnostic. document/diagnostic は具体的な reader/writer に依存しない。パッケージの循環依存を禁止する。

## Security & determinism

入力上限を decode 前後と解析・リソース処理に適用。XML/HTML は構造化生成とエスケープを優先。ネットワーク無効、ファイルアクセス境界、出力確定時の安全性をテストする。日時、乱数、識別子、ZIP 順序、圧縮設定等の非決定性を管理する。EPUB 必須日時等の扱いは規格確認後 ADR 化。

## Trade-offs

共通 IR により N×M の個別変換を回避するが、形式間の表現力差は残る。初期は文書全体をメモリ上で扱い、計測に基づいてストリーミングや章単位処理を導入する。完全可逆性を約束しない。
