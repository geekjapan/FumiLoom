# 入力文字コードと原文位置

Reader は指定された方式で先頭から解釈する。空指定は UTF-8。CR、LF、CRLF をデコード時にそのまま保ち、原文位置は BOM を含む入力の 0 始まりの半開バイト範囲で表す。元入力とデコード済み UTF-8 本文はそれぞれ 8 MiB を上限とする。

| 指定値 | 対応範囲と差 |
| --- | --- |
| `utf-8` | Unicode の UTF-8。先頭の BOM を一つ除去する。正しく符号化された U+FFFD はそのまま保持する |
| `shift_jis` | Unicode の旧 Shift-JIS 対応表 v2.0 を使用する JIS X 0201 / X 0208 プロファイル。制御バイトは同じコードポイントへ写す。5C は U+00A5、7E は U+203E、81 60 は U+301C（波ダッシュ）。CP932 の拡張は未定義 |
| `cp932` | Microsoft の Windows CP932。5C は U+005C、7E は U+007E、81 60 は U+FF5E（全角チルダ）、87 40 は U+2460（①）。F0 40～F9 FC の有効な組み合わせは私用領域 U+E000～U+E757 に写す。80 は U+0080、A0・FD～FF は U+F8F0～U+F8F3 に写す |

診断の重大度は `error`。違反を検出した時点で文書の生成を止める。

| 診断 | 原文位置 |
| --- | --- |
| `invalid-encoding` | 不正な UTF-8 シーケンスの先頭バイト、または旧文字コードの不正な単バイト・後続バイトを含む組 |
| `undefined-encoding` | 形式上は二バイトの組だが採用表に対応がない位置。例は両方式とも 81 AD |
| `truncated-encoding` | 末尾で切断された文字の先頭から入力末尾まで |
| `input-size-limit` | 入力上限を超えた最初のバイト |
| `decoded-size-limit` | デコード結果が上限を超える最初の文字の元バイト範囲 |

## データ来歴と再生成

2026-11-28 に maintainer が Unicode License v3 に基づく変換表の同梱と個別の権利・出典表示を承認した。Unicode が公開する Public 以下のデータファイルの条件に従う。配布物にはバイナリに組み込んだ表の権利表示と許諾文を添える。[利用条件](https://www.unicode.org/copyright.html)・[同梱の Unicode License v3](../internal/decode/UNICODE-LICENSE.txt)

| 資料 | 版・利用方法 | 原資料 SHA-256 |
| --- | --- | --- |
| [SHIFTJIS.TXT](https://www.unicode.org/Public/MAPPINGS/OBSOLETE/EASTASIA/JIS/SHIFTJIS.TXT) | Unicode 1.1、対応表 v2.0、2015-12-02 ヘッダー更新。「© 2015 Unicode®, Inc.」および [原表の Terms of Use](https://www.unicode.org/terms_of_use.html)。二バイトの順方向対応を抽出 | `52d6467329db0753c4a658591a3b2b2efdf9bef39ea11d6d1c0c4187917a2368` |
| [CP932.TXT](https://www.unicode.org/Public/MAPPINGS/VENDORS/MICSFT/WINDOWS/CP932.TXT) | Microsoft、Unicode 2.0、対応表 v2.01、1998-04-15。二バイトの順方向対応を抽出 | `c9bc0b0cd42e0fbcb82a09635bb5abed86afbdd4abc9e76fa5716638217cb59f` |
| [bestfit932.txt](https://www.unicode.org/Public/MAPPINGS/VENDORS/MICSFT/WindowsBestFit/bestfit932.txt) | Microsoft Windows ANSI/OEM Japanese、ディレクトリ上の版日 2006-10-04。MBTABLE と DBCSTABLE で追加単バイトと私用領域の順方向対応を確認 | `2614cfea35c3c86c41d33198793a84ca44edee3cf0ee0013a61a43fba4ece331` |

生成には Python 3 の標準ライブラリを使う。上のリンクから同名の SHIFTJIS.TXT と CP932.TXT を任意のディレクトリに保存し、そのディレクトリを指定する。スクリプトは入力ハッシュを照合し、有効な先頭 60 種・後続 188 種の組ごとに 16 ビットのコードポイントをビッグエンディアンで格納する。未定義の組は 0。生成結果の SHA-256 も照合する。Go のビルド・変換・通常の CI ではローカルの生成済み表を利用する。

```sh
python3 internal/decode/tables.py --rebuild-from /path/to/mapping-files
python3 internal/decode/tables.py
```

| 生成物 | SHA-256 |
| --- | --- |
| `shift_jis.bin` | `75f85096d2cc02a52437dcb2df89016c7f3508cc0934bc110ff5b97a7fa0b657` |
| `cp932.bin` | `2b23245289bc81626223cf34f8f703d93b9597a8a6625525b96cc7ac8a5f21a8` |

単体試験と fuzz の入力は自作。二つの名前で同じ入力を読み、波ダッシュ・機種依存文字・未定義の穴・改行を含む各文字の元位置を照合する。
