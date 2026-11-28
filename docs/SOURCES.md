# M0 の出典と来歴

2026-11-28 に確認。実装と fixture の基準はこのリポジトリの要求、ADR、以下の公開仕様の機能記述である。

| 用途 | 出典・版 | 権利・取り扱い |
| --- | --- | --- |
| Reader の区切りと見出し | 青空文庫「注記一覧」2022-01-01 改訂。[見出し](https://www.aozora.gr.jp/annotation/heading.html)、[その他](https://www.aozora.gr.jp/annotation/etc.html) | [目次の CC BY 4.0 表示](https://www.aozora.gr.jp/annotation/)。書式上の事実のみ参照。解説文・作例・作品本文を収録しない |
| EPUB の package、nav、OCF | [W3C EPUB 3.3、2026-01-13 勧告](https://www.w3.org/TR/2026/REC-epub-33-20260113/) | W3C permissive document license。規格を参照しマークアップを独自に作成 |
| 使用可能な文字とルビ | [XML 1.0 Fifth Edition](https://www.w3.org/TR/xml/#charsets)、[HTML Living Standard](https://html.spec.whatwg.org/multipage/text-level-semantics.html#the-ruby-element) 参照日時点 | W3C 文書規約、WHATWG Living Standard の権利表示に従う。文字条件と要素の意味を参照、規格本文の転載なし |
| コンパイラ・標準ライブラリ | [Go 1.26](https://go.dev/doc/go1.26)、検証版 1.26.11 | [Go BSD-style license](https://go.dev/LICENSE)。配布バイナリでは Go の権利表示も確認する。製品 Go module に外部依存なし |
| 適合検証 | [W3C EPUBCheck 5.3.0](https://github.com/w3c/epubcheck/releases/tag/v5.3.0) | BSD-3-Clause、検証専用。製品へ同梱しない。アーカイブの SHA-256 は CI が照合する |
| 静的解析・脆弱性 DB 照合 | [Staticcheck](https://github.com/dominikh/go-tools) v0.8.2、[govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck) v1.10.0 | MIT、BSD-3-Clause。検証時のみ取得・実行。脆弱性データの内容は実行日に依存 |
| CI | [actions/checkout](https://github.com/actions/checkout) v6.0.2、[actions/setup-go](https://github.com/actions/setup-go) v6.3.0 | MIT。ワークフローに commit SHA を固定、contents: read。製品への同梱なし |

## 自作物と判断権限

M0 の Go コード、ZIP 内の固定マークアップ、原稿 testdata/lantern.txt、期待値、検証スクリプトはこの開発で AI 支援を用いて作成した。仕様確認には上記資料を利用し、対象外実装のコード・テーブル・テンプレート・テスト・生成結果を取得せずに設計した。追加のフォント、画像、外字データは同梱していない。変更来歴は Git の各コミットで追える。

maintainer が目的・範囲を指定し、作業ブランチの公開を承認した。学習データ由来の一致を完全に排除できるという評価や、公開リリースの権利承認は行っていない。疑義が生じた場合はその成果物の利用と配布を止め、[独立実装規約](CLEANROOM.md) の判断手順に従う。
