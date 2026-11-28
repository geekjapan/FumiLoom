# 書記素境界と異体字列

デコード済み UTF-8 に Unicode 17.0.0 の既定の拡張書記素境界を適用する。結合文字、補助異体字セレクター、絵文字の ZWJ 列、国旗、インド系文字の結合等を一まとまりとして走査できる。各範囲は原文字列への半開バイト区間であり、走査による正規化・置換はない。原入力の符号化が UTF-8 と異なる場合、Reader がデコーダーの写像で原バイト位置を求める。境界規則の根拠は [UAX #29 改訂 47](https://www.unicode.org/reports/tr29/tr29-47.html)。

補助異体字セレクター U+E0100–U+E01EF の直前に Ideographic 属性を持ち、正準分解・互換分解を持たない文字がある場合、固定した IVD で二文字の組を照合する。収載された組は `registered`、収載されていない組は `unregistered` として双方の文字を返す。それ以外は `misplaced` としてセレクター自体を返す。結合文字を飛ばして別の基底に結び付ける処理はしない。U+FE00–U+FE0F は書記素境界判定の対象で、IVD の登録照合対象外。フォントにおける字形の有無は判定しない。[UTS #37 改訂 16](https://www.unicode.org/reports/tr37/tr37-16.html)

ルビや訓点に用いる漢字の分類は Unicode 17.0.0 の Script=Han を使う。拡張 I・J や互換漢字を含む。Tangut・Nüshu は別の Script に属する。IVS の基底条件とは独立に判定する。

## 原資料ごとの評価

Unicode のデータ利用条件は `Public/` および `ivd/data/` 配下のコンピューターデータを対象に、個別の指定がある場合を除いて Unicode License v3 を適用する。下表の各ファイルのヘッダーと掲載元の条件を確認し、各用途で同ライセンスに基づいて同梱する。UCD と emoji-data の著作権表示は © 2025 Unicode, Inc.、IVD_Sequences は Copyright 2006–2026 Unicode, Inc.。許諾は著作権・許諾表示の保持を条件に改変・再配布を認める。配布時は関連文書に [許諾全文](../internal/decode/UNICODE-LICENSE.txt) を含める。規格の本文、字形図版、コレクションのフォントは収録対象外。[Terms of Use](https://www.unicode.org/copyright.html)・[Unicode License v3](https://www.unicode.org/license.txt)

| 原資料 | 本件に使う内容と収録形態 | 原ファイル SHA-256 |
| --- | --- | --- |
| [Scripts.txt](https://www.unicode.org/Public/17.0.0/ucd/Scripts.txt) | Script=Han の範囲をルビ・訓点に使用。各行に付記された General_Category の Mn・Mc・Me をエントリ名の結合記号判定に使用 | `9f5e50d3abaee7d6ce09480f325c706f485ae3240912527e651954d2d6b035bf` |
| [GraphemeBreakProperty.txt](https://www.unicode.org/Public/17.0.0/ucd/auxiliary/GraphemeBreakProperty.txt) | Grapheme_Cluster_Break。GB3–9b・12–13 の分類だけを生成表に収録 | `d6b51d1d2ae5c33b451b7ed994b48f1f4dc62b2272a5831e7fd418514a6bae89` |
| [emoji-data.txt](https://www.unicode.org/Public/17.0.0/ucd/emoji/emoji-data.txt) | Extended_Pictographic。GB11 用のビットを収録 | `2cb2bb9455cda83e8481541ecf5b6dfda66a3bb89efa3fa7c5297eccf607b72b` |
| [DerivedCoreProperties.txt](https://www.unicode.org/Public/17.0.0/ucd/DerivedCoreProperties.txt) | Indic_Conjunct_Break。GB9c 用の分類を収録 | `24c7fed1195c482faaefd5c1e7eb821c5ee1fb6de07ecdbaa64b56a99da22c08` |
| [PropList.txt](https://www.unicode.org/Public/17.0.0/ucd/PropList.txt) | Ideographic。IVS の基底候補の判定に使用 | `130dcddcaadaf071008bdfce1e7743e04fdfbc910886f017d9f9ac931d8c64dd` |
| [DerivedNormalizationProps.txt](https://www.unicode.org/Public/17.0.0/ucd/DerivedNormalizationProps.txt) | NFKD_QC=N を IVS 基底候補から除外。NFC_QC=N・M をエントリ名から除外 | `71fd6a206a2c0cdd41feb6b7f656aa31091db45e9cedc926985d718397f9e488` |
| [GraphemeBreakTest.txt](https://www.unicode.org/Public/17.0.0/ucd/auxiliary/GraphemeBreakTest.txt) | 公式適合性ベクトル全 766 件。原ファイルを試験専用に収録 | `e2d134d2c52919bace503ebb6a551c1855fe1a1faec18478c78fff254a1793ec` |
| [IVD_Sequences.txt](https://www.unicode.org/ivd/data/2026-08-03/IVD_Sequences.txt) | 2026-08-03 版の六コレクションから基底とセレクターの組だけを収録。重複をまとめ、字形名・識別子を含めない | `2b466659c2bfde1c52e60bd9fc883ab14dfa5c583df024b80352420265d2cd87` |

## 再生成と照合

表にリンクした原ファイル八点をそのファイル名で同一ディレクトリに保存する。生成スクリプトは原ファイルの SHA-256 を照合し、生成結果の SHA-256 も照合してから書き出す。生成・通常変換・試験はネットワーク接続不要。

```sh
python3 internal/grapheme/tables.py --rebuild-from /path/to/unicode-inputs
python3 internal/grapheme/tables.py
go test ./internal/grapheme
```

| 同梱生成物 | 内容 | SHA-256 |
| --- | --- | --- |
| nfc-name.bin | ZIP・CBZ の名前用。0 は通常、1 は結合記号、2 は NFC_QC=N または M。同値区間の終点 32 ビットと分類 1 バイトを格納 | `3eac5e1f3d068bbca9d2649b0377c5a34d1f60b71dc3f43dea86243018db177c` |
| han.bin | Script=Han の範囲の始点・終点をビッグエンディアン 32 ビットで格納 | `2eff84e40272c0b437a61db3d2f96fcea1b875feab1bfcb2da9c035d50f4fa99` |
| properties.bin | GCB、Extended_Pictographic、InCB、分解のない Ideographic を 1 バイトに格納。同値区間の最終コードポイントをビッグエンディアン 32 ビットで前置 | `1d0b56a4b4c9dcbbf0e6226a06cdd51ab04828ebef483fd2a20561f2b982b107` |
| ivs.bin | 基底を上位 24 ビット、セレクターの U+E0100 からの差を下位 8 ビットに格納した昇順の 29,642 組 | `f2e833437e99747dbff248aa5ce7d4046895be5817d336fd9acdf28d946f29c7` |

Go の境界判定・登録照合と自作試験はこのプロジェクトで実装した。固定した表の更新時には、変更後の原資料ごとに版・条件を判断し直し、適合性試験と元位置の回帰試験を実行する。

## ZIP・CBZ のエントリ名

エントリ名は Unicode 17.0.0 の NFC_Quick_Check が全文字 Yes のものに限る。合成済みの濁音・アクセント付き文字・ハングル音節は使用できる。合成候補の文字は単独でも拒否する。さらに、正準結合クラスの順序による別名を防ぐため、General_Category が Mn・Mc・Me の文字が隣接する名前も拒否する。例えば U+0315 と U+0316 はともに Yes だが正準結合クラスは 232 と 220 で、NFC では順序が入れ替わる。この制限によって一部の正規化済みファイル名も対象外になる。原稿本文とその元バイト位置は保持する。[UAX #15 §9](https://www.unicode.org/reports/tr15/tr15-57.html#Detecting_Normalization_Forms)

## Unicode スカラーと出版用文字

サロゲートは Unicode スカラー値の対象外で、UTF-8 入力の段階でエラーになる。Unicode 非文字はスカラー値に含まれ、XML 1.0 の Char 規則を別途適用する。U+FFFE と U+FFFF は XML に書けず、U+FDD0 と補助面末尾の U+1FFFE 等は Char の範囲に入る。許容されたスカラー値には字形の存在を要求しない。禁止文字は文書検証でエラーとなる。本文の表記・符号点順序は保持する。[XML 1.0 §2.2](https://www.w3.org/TR/xml/#charsets)・[Unicode 非文字 FAQ](https://www.unicode.org/faq/private_use.html#noncharacters)
