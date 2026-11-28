# Security Policy

## Status

FumiLoom は M4 の開発版であり、サポート対象のリリースはまだない。公開リリース前にサポート方針・報告窓口を整備する。

## Reporting

脆弱性は公開 Issue に詳細な再現手順、秘密、実データを掲載せず、GitHub の Private vulnerability reporting が利用可能な場合はそれを利用する。利用できない場合は maintainer に非公開連絡手段を確認する。現時点で特定のメール窓口や応答 SLA は約束しない。

## Threat model

入力テキスト、注記、ZIP、画像、フォント、ファイル名、メタデータは信頼しない。利用者の権限で動作する CLI/ライブラリが主な対象。

- Offline by default: 任意 URL の取得、SSRF、外部参照、外部実体、スクリプトやコマンドの実行を既定で禁止。
- Safe filesystem: 絶対パス、親ディレクトリへの遡及、symlink 経由の境界逸脱、Zip Slip、意図しない既存ファイル上書きを防ぐ。
- Resource limits: 圧縮/展開サイズ、要素数、画像サイズ、注記の深さ・長さ、処理時間などに制限を設け、ZIP Bomb やメモリ/CPU 枯渇に対応する。
- Safe output: HTML/XHTML/XML の文脈別エスケープ、危険な URL・埋め込み・スクリプトの拒否。生成 EPUB の外部参照や実行可能なコンテンツを既定で許容しない。
- Failure safety: 出力失敗時に部分ファイルを残さない設計、明示的な上書き許可、取消可能な処理。診断に機密原文を不要に出さない。
- Supply chain: 依存固定、脆弱性・ライセンス検査、SBOM、最小権限 CI、署名/来歴の検討。

詳細な要求と検証は [REQUIREMENTS](docs/REQUIREMENTS.md) と [TESTING](docs/TESTING.md) を参照。

画像の読み込みは明示された root 内に限定し、開いたハンドルから形式・サイズ・寸法・内容を検査する。独自 Resolver の信頼境界、同一ファイルの出力保護、通常モードでも拒否する条件は [リソース仕様](docs/RESOURCES.md) と [CLI](docs/CLI.md) に記載する。

Markdown・HTML のリンクは型付きの受動的な宛先として検証し、変換中には取得しない。書庫は許可したエントリだけをメモリから読み、保存済み IR の画像は明示された Resolver に限定して照合する。[書庫](docs/ARCHIVES.md)・[JSON](docs/JSON_INPUT.md)・[HTML/XHTML](docs/HTML_INPUT.md)
