# 配布候補の来歴・権利・検査

配布候補の ZIP は、FumiLoom の実行ファイル、MIT の LICENSE、導入手順、第三者表示、SBOM、未署名の来歴、SHA-256 リストを含む。コーパス、画像、フォント、適合試験、検証アプリケーションは配布対象外。[配布・再ビルド手順](DISTRIBUTION.md)

| 配布対象 | 由来・確認 |
| --- | --- |
| FumiLoom のコード | MIT。ソースコミットを固定し、CLI に版と SHA を埋め込む。製品 Go module は1個。依存する外部 Go module は0個。 |
| Go ランタイム・標準ライブラリ | Go 1.26.11。実行ファイルの build info と対象別の標準パッケージ一覧を照合。Go の BSD-3-Clause 許諾と追加特許許諾を同梱。AMD64 の memmove に含まれる Lucent・Vita Nuova の MIT 表示、math の Sun・Moshier の表示も添付。[Go の許諾](https://go.dev/LICENSE)・[配布用の表示](../THIRD_PARTY_NOTICES.txt) |
| Studio の UI 資源 | プロジェクト内で作成した HTML・CSS・JavaScript。MIT の同じ権利表示を適用し、埋め込み資源と SPDX 台帳に3ファイルを収録する。外部フォント・スクリプト・画像は使用しない。 |
| Shift_JIS・CP932 対応表 | Unicode が公開する独立資料から生成した2表。JIS 第1面の組み込み外字は同じ承認済み Shift_JIS 表を使用する。個別条件、取得元、版、元・生成バイトのハッシュは[符号化の台帳](encoding.md)・[外字の照合記録](GAIJI.md)。 |
| Unicode 属性・書記素・IVS・ZIP 名の検査表 | Unicode 17.0.0 および IVD 2026-08-03。4表。Unicode License v3 と著作権表示を配布。原資料8点、生成物、試験専用ベクトルを区別して管理。[Unicode 台帳](UNICODE.md)・[データ利用条件](https://www.unicode.org/copyright.html) |

Go コンパイラとリンカはビルド用。Python 3 はパッケージ生成・検証用。staticcheck v0.8.2、govulncheck v1.10.0 とその依存、EPUBCheck 5.3.0 と Java、ブラウザ・専用リーダーは開発・検証環境で使う。GitHub Actions はコミット SHA、EPUBCheck の取得はバージョンと ZIP の SHA-256、Go 検証ツールは版と Go module sum を照合する。govulncheck のデータベースは実行時点の既知情報で、更新後は同じコードでも結果が変わり得る。

| M6 のローカル検証用ツール | 版・取得元・権利 |
| --- | --- |
| Python MCP SDK | 1.27.0 を実クライアント試験に使用。PyPI 配布、MIT。[配布元](https://pypi.org/project/mcp/1.27.0/)・[当該タグの許諾](https://github.com/modelcontextprotocol/python-sdk/blob/v1.27.0/LICENSE) |
| Google Chrome | Studio の操作確認に検証機の Chrome と Chrome DevTools Protocol を使用。M6 受入時は `158.0.8127.88`。実行版には Google Chrome の利用条件が適用される。[検証時の版](verification/m6-studio/results.json)・[取得元](https://www.google.com/chrome/)・[利用条件](https://www.google.com/chrome/terms/) |
| Python websockets | 16.0 を DevTools への接続に使用。PyPI 配布、BSD-3-Clause。[配布元とライセンス表示](https://pypi.org/project/websockets/16.0/) |

これらのツールはローカルの検証工程でのみ使う。製品依存、配布 ZIP、配布用 SBOM には含めない。

## SBOM と検証

`python3 scripts/m5_supply.py audit` は製品の module 一覧、6表、試験用ベクトル、4つのライセンス文書、2つの Go 検証ツールの module sum を照合する。CI はこの検査と既存の staticcheck、govulncheck を実行する。

配布スクリプトはビルドした各バイナリから Go 版、GOOS、GOARCH、CGO、trimpath、主 module を読み取り、外部 module のリンクがあれば失敗する。ソースの実際の embed 対象が文字データ6表と Studio 3資源の台帳に一致すること、各資源の完全なバイト列が配布実行ファイルに存在すること、コミット SHA と版を含むことを検査する。候補ごとに SPDX 2.3 JSON を生成し、配布実行ファイルと全埋め込み資源の SHA-256、適用ライセンス、Go のビルド時と静的リンク時の関係を記録する。標準パッケージ一覧はターゲットのビルド依存グラフで、関数単位のリンク後の到達性は計測対象外。[SPDX 2.3 仕様](https://spdx.github.io/spdx-spec/v2.3.1/)

`provenance.json` はソース、コミット、版、対象、ツールチェーン、バイナリのビルド設定、バイナリ・SBOM・各権利文書・埋め込み資源の SHA-256 を記録する。SBOM の時刻は再生成に使えるコミット日時。各メタデータを同じコミットと配布バイナリから再計算してバイト単位で照合し、アーカイブの内部・外部チェックサムを別途確認する。最終的な材料とバイナリの対応は2つのクリーンなチェックアウトでの再ビルドでも確認する。

## M5 の実測

macOS arm64 で台帳の原資料10点（符号化2点、UCD・IVD 8点）から隔離したディレクトリで再生成し、生成6表と公式試験ベクトル1点のバイトがリポジトリと一致した。配布用メタデータを生成・再計算し、改変した SBOM の拒否を確認した。ローカルに取得した SPDX 2.3.1 公式 JSON Schema の SHA-256 は `4126dc29f15e92feec92e9622f4939131ad58b125d6f578aa93e980a6e6f3212` で、生成 SBOM のスキーマ照合が成功した。[公式スキーマ](https://github.com/spdx/spdx-spec/blob/v2.3.1/schemas/spdx-schema.json)

## 公開前の判断

来歴は未署名。再計算で内容を検査できるが、発行者の身元や CI 実行の真正性を暗号学的に証明しない。公開承認後に GitHub Artifact Attestations を採用する場合は、承認済みワークフローと identity、対象コミット、署名対象のアーカイブ digest、OIDC と attestation 書き込み権限を限定し、別環境で期待する repository・workflow・digest を検証する。M5 は署名・公証・SLSA レベルの認定を行っていない。権利表示の充足、実装の独立性、公開許諾は公開前に maintainer が確認する。[SLSA Provenance](https://slsa.dev/provenance/v1)・[独立実装規約](CLEANROOM.md)・[公開前の確認](RELEASE_CHECKLIST.md)
