# 出典と来歴

2026-11-28 に確認。実装と fixture の基準はこのリポジトリの要求、ADR、以下の公開仕様の機能記述である。

| 用途 | 出典・版 | 権利・取り扱い |
| --- | --- | --- |
| Reader の区切りと見出し | 青空文庫「注記一覧」2022-01-01 改訂。[見出し](https://www.aozora.gr.jp/annotation/heading.html)、[その他](https://www.aozora.gr.jp/annotation/etc.html) | [目次の CC BY 4.0 表示](https://www.aozora.gr.jp/annotation/)。書式上の事実のみ参照。解説文・作例・作品本文を収録しない |
| EPUB の package、nav、OCF | [W3C EPUB 3.3、2026-01-13 勧告](https://www.w3.org/TR/2026/REC-epub-33-20260113/) | W3C permissive document license。規格を参照しマークアップを独自に作成 |
| 使用可能な文字とルビ | [XML 1.0 Fifth Edition](https://www.w3.org/TR/xml/#charsets)、[HTML Living Standard](https://html.spec.whatwg.org/multipage/text-level-semantics.html#the-ruby-element) 参照日時点 | W3C 文書規約、WHATWG Living Standard の権利表示に従う。文字条件と要素の意味を参照、規格本文の転載なし |
| コンパイラ・標準ライブラリ | [Go 1.26](https://go.dev/doc/go1.26)、検証版 1.26.12 | [Go BSD-style license](https://go.dev/LICENSE)。配布バイナリでは Go の権利表示も確認する。製品 Go module に外部依存なし |
| 適合検証 | [W3C EPUBCheck 5.3.0](https://github.com/w3c/epubcheck/releases/tag/v5.3.0) | BSD-3-Clause、検証専用。製品へ同梱しない。アーカイブの SHA-256 は CI が照合する |
| 静的解析・脆弱性 DB 照合 | [Staticcheck](https://github.com/dominikh/go-tools) v0.8.2、[govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck) v1.10.0 | MIT、BSD-3-Clause。検証時のみ取得・実行。脆弱性データの内容は実行日に依存 |
| CI | [actions/checkout](https://github.com/actions/checkout) v6.0.2、[actions/setup-go](https://github.com/actions/setup-go) v6.3.0 | MIT。ワークフローに commit SHA を固定、contents: read。製品への同梱なし |

## JPEG の標準 XMP

[Adobe XMP Specification Part 3, Storage in Files（2020 年 1 月）](https://github.com/adobe/XMP-Toolkit-SDK/blob/main/docs/XMPSpecificationPart3.pdf) の JPEG 節から APP1 の識別子・配置・符号化を確認した。Adobe 著作権表示のある仕様書を参照し、本文・作例・SDK コードは転載していない。[受入範囲](RESOURCES.md)の検査コードと試験用 XML は AI 支援で自作し、Go 標準ライブラリで生成した試験画像とともにプロジェクトの MIT License を適用する。

## JPEG の Exif とプログレッシブ符号化

[CIPA DC-X008-2019](https://www.cipa.jp/std/documents/e/DC-X008-Translation-2019-E.pdf) 4.6、4.7.2 の TIFF・APP1 構造と、[ITU-T T.81（1992）](https://www.w3.org/Graphics/JPEG/itu-t81.pdf) 附属書 B、G のマーカー、帯域選択、逐次近似を参照した。各団体の著作権表示のある規格を機能の確認に用い、本文、図表、画像は転載していない。[対応範囲](RESOURCES.md)はプロジェクトが定めた。

実装、試験用の Exif・XMP、スキャン境界用の単色画像、次のグラデーション画像と検証コードは AI 支援による自作で、プロジェクトの MIT License を適用する。ベースライン画像は M2 の自作素材と Go 標準ライブラリを使う。グラデーションの生成時のみ [ImageMagick 6.9.12-98 Q16](https://legacy.imagemagick.org/script/license.php) を使用した。製品への同梱や実行時の依存はない。

```sh
convert -size 19x13 gradient:white-black -strip -interlace Plane resource/testdata/gray.jpg
convert -size 19x13 gradient:red-blue -strip -interlace Plane resource/testdata/color.jpg
```

## Web 小説の注記と表紙

[Issue #72](https://github.com/geekjapan/FumiLoom/issues/72) の機能要件と上記 EPUB 3.3 の manifest プロパティ `cover-image` を参照した。拡張記法の解釈は[本プロジェクトの定義](WEB_NOVEL.md)に従う。試験原稿と検証コードは AI 支援で自作し、画像は M2 の自作素材を再利用した。いずれもプロジェクトの MIT License を適用する。外部作品と連携先のコードは使用していない。

## 自作物と判断権限

M0 の Go コード、ZIP 内の固定マークアップ、原稿 testdata/lantern.txt、期待値、検証スクリプトはこの開発で AI 支援を用いて作成した。仕様確認には上記資料を利用し、対象外実装のコード・テーブル・テンプレート・テスト・生成結果を取得せずに設計した。追加のフォント、画像、外字データは同梱していない。変更来歴は Git の各コミットで追える。

maintainer が目的・範囲を指定し、作業ブランチの公開を承認した。学習データ由来の一致を完全に排除できるという評価や、公開リリースの権利承認は行っていない。疑義が生じた場合はその成果物の利用と配布を止め、[独立実装規約](CLEANROOM.md) の判断手順に従う。


## M1 で追加した資料と成果物

2026-11-28 確認。青空文庫「注記一覧」の[ルビ](https://www.aozora.gr.jp/annotation/etc.html)と[見出し](https://www.aozora.gr.jp/annotation/heading.html)から記号・範囲・文字種に関する規則を参照し、境界判定と fixture を独自に作成した。結合文字の script 判定には Unicode [ScriptExtensions](https://www.unicode.org/Public/UCD/latest/ucd/ScriptExtensions.txt) を仕様参照し、本文の正規化や同表の転載を行わない。書誌ヘッダーは FumiLoom 独自仕様である。

Shift_JIS と CP932 の表は Unicode License v3 の適用を受ける第三者データ。maintainer は権利表示・出典・ハッシュを付けた同梱を承認した。原表、Windows 追加対応、生成形式、承認、許諾本文、整合性検査は [文字コードの来歴](encoding.md) に記録した。Go module の外部依存は追加していない。

testdata/m1/chapters.tsv の章題・文、scripts/m1_verify.py の生成規則・独立期待値は、この開発で AI 支援を用いて作成した MIT のテスト素材。既存作品、変換器のテーブルや出力例を試験素材にしていない。テストの符号化は Python の標準 codec を使用し、JIS と Windows の相違点は原資料由来のバイト値で追加検証する。

## M2 で追加した資料と成果物

青空文庫の注記一覧（CC BY 4.0）から対象指定・範囲・図版の書式を確認した。個別の参照先は [インライン注記](ANNOTATIONS_INLINE.md) と [ブロック注記](ANNOTATIONS_BLOCK.md) に記録した。スタイルシートは [CSS Writing Modes 3](https://www.w3.org/TR/css-writing-modes-3/)、[CSS Text Decoration 3](https://www.w3.org/TR/css-text-decor-3/)、[CSS Fragmentation 3](https://www.w3.org/TR/css-break-3/)、[CSS Logical Properties](https://www.w3.org/TR/css-logical-1/) の機能記述から独立に作成した。各 W3C 文書の利用条件に従い、規格本文や既存 CSS を同梱しない。PNG・JPEG・JFIF の出典は [画像リソース](RESOURCES.md) に記録した。

試験用の信号所原稿・図版二点・期待値・描画スクリプトは本プロジェクトの AI 支援による自作物（MIT）。表示証跡には開発環境のブラウザによる原稿の描画を記録した。フォントの再配布は行わない。Unicode の第三者データには引き続き個別の権利表示を適用する。

## M3 の資料と自作物

Unicode 17.0 の書記素境界に必要な UCD、emoji-data、公式適合性試験および 2026-08-03 版 IVD を個別に確認した。原資料・生成表の SHA-256、許諾、再生成手順は [Unicode 出典台帳](UNICODE.md)。本文には正規化を適用しない。[UAX #15](https://www.unicode.org/reports/tr15/)

外字の指定形式と JIS 共通範囲は [外字解決](GAIJI.md)、割り注・訓点等の公開仕様は [対応注記](ADVANCED_ANNOTATIONS.md) に明記する。M3 の原稿、マップの試験用対応、期待値、スタイルはこの開発で AI 支援により作成した。字形の実測には検証機のフォントを使用した。配布物にフォントを含めない。

複合枠と訓点の配置には W3C CSS Grid Layout Level 1 と CSS Viewport Module Level 1 の zoom の機能記述を用いた。後者は編集草案であり、読書システムによって対応範囲が異なる。[参照箇所と実装範囲](ADVANCED_OUTPUT.md)

ルビの分類と組版上の差は W3C Group Note「Requirements for Japanese Text Layout」の §3.3 を参照した。W3C 文書利用条件に従い、図・作例は収録しない。[JLReq](https://www.w3.org/TR/jlreq/)

## M4 の参照仕様と試験素材

Markdown の構文は John MacFarlane による CommonMark 0.31.2（2024-01-28、CC BY-SA 4.0）の機能記述を参照し、対応プロファイル・実装・原稿・期待値を独立に作成した。公式の全文・適合試験の複製は配布していない。[CommonMark](https://spec.commonmark.org/0.31.2/)

安全な HTML プロファイルには WHATWG Living Standard の parsing、XHTML には W3C XML 1.0 第5版、JSON には IETF RFC 8259（2017）、ZIP のレコード形式には PKWARE APPNOTE を参照した。各発行元の規格文書として参照し、規格本文・実装・テストを取り込んでいない。製品は Go 標準ライブラリを使い、新規の外部 Go module は追加していない。[HTML](https://html.spec.whatwg.org/multipage/parsing.html)・[XML](https://www.w3.org/TR/xml/)・[RFC 8259](https://www.rfc-editor.org/rfc/rfc8259)・[ZIP APPNOTE](https://pkware.cachefly.net/webdocs/casestudies/APPNOTE.TXT)

M4 の原稿・パッケージ・比較用期待値・画面検証は本プロジェクトで AI 支援により作成した MIT の試験素材。図版には M2 で作成した権利確認済みの素材を利用する。既存 Unicode データの個別許諾は継続する。

## M5 の来歴

実書籍は青空文庫の公式作品目録・作品カードとファイルの利用条件を個別に確認し、検証時だけ取得する。書名・クレジット・記法分類・ハッシュ・取得日を[実書籍台帳](verification/m5-corpus-manifest.json)に記録する。青空文庫の作品目録から抽出・再構成した書誌事項には台帳記載の CC BY 4.0 の表示を適用する。各作品の本文・図版を製品に収録しない。

Go 標準ライブラリの追加表示、文字対応表の版・ハッシュ、再生成結果、SPDX SBOM と未署名来歴の検証は[供給網の記録](SUPPLY_CHAIN.md)を参照する。新規の製品用外部 Go module は0件。

## M6 の参照仕様

MCP stdio、初期化、ツール、キャンセルは Model Context Protocol 2025-11-25。HTTP での成果物ダイジェストは RFC 9530。通信仕様の記述を参照して独立実装し、Studio の HTML・CSS・JavaScript と試験原稿は本プロジェクトで作成した。[MCP](https://modelcontextprotocol.io/specification/2025-11-25)・[RFC 9530](https://www.rfc-editor.org/rfc/rfc9530)

実クライアント・ブラウザ検証で使う Python MCP SDK と Google Chrome / Chrome DevTools Protocol の版、取得元、利用条件は[供給網の記録](SUPPLY_CHAIN.md)を参照。[Chrome DevTools Protocol](https://chromedevtools.github.io/devtools-protocol/)

## CLI 検証スキル

[verify-fumiloom](../.agents/skills/verify-fumiloom/SKILL.md) は AI 支援で作成した本プロジェクトの検証用コード（MIT）。docs/CLI.md と自作の testdata/lantern.txt を基準に scripts/check_outputs.py を再利用する。ローカルの Go と Python 3 標準ライブラリのみを使い、追加データや外部パッケージは同梱しない。

## ジョブ確定時の順序検証

[verify-job-commit](../.agents/skills/verify-job-commit/SKILL.md) は ADR 0008 と application/jobs.go に基づく AI 支援の自作検証コード（MIT）。application/jobs_test.go のヘルパーと自作の短い入力を使う。Go 標準のテストと一時オーバーレイ、Python 3 標準ライブラリで実行し、外部モデルや実書籍を使用しない。
