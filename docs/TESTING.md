# FumiLoom の検証

リポジトリのルートで次を実行する。ローカルと GitHub Actions は同じスクリプトを使う。

```sh
scripts/verify.sh
```

Bash、Go、Python 3.8 以降、Java、EPUBCheck 5.3.0 を用意する。EPUBCheck は PATH 上の `epubcheck`、または `EPUBCHECK_JAR` に指定した展開済み配布物の `epubcheck.jar` を使う。スクリプトはバージョンを確認し、警告も失敗にする。CI は W3C のリリース ZIP の SHA-256 を照合して展開する。[EPUBCheck 5.3.0 配布元](https://github.com/w3c/epubcheck/releases/tag/v5.3.0)

検証環境では Go 1.26.11 を指定する。初回のツール取得と脆弱性データベース照会にはネットワークが必要。製品依存とライセンスは [SOURCES.md](SOURCES.md) に記載する。

## M0 回帰試験

| 対象 | 要求 | 検査方法 |
| --- | --- | --- |
| Reader | FR-01、03、04、05 | `reader` のテストで BOM と改行、原バイト位置、空入力、ルビと見出し、未知注記、異常構文の回復を確認 |
| IR と入出力 | FR-06、07、12、NFR-02、05 | IR の型・範囲、異常文字、キャンセル、入出力エラー、CLI の終了コードと既存ファイル保護を Go テストで確認 |
| 3 形式の意味 | FR-04、05、07 | 自作原稿 `testdata/lantern.txt` を実 CLI で変換。JSON はブロックとインライン要素、HTML は本文の子要素、EPUB は OPF の spine が指す XHTML を解析。`scripts/check_outputs.py` の手書きの期待値と照合 |
| 警告と strict | FR-05、12 | 未知注記 `［＃光る］` を 3 形式で可視化し、標準エラーの `unknown-annotation` を確認。strict は終了コード 3 で失敗し EPUB を作成しない |
| EPUB 適合性 | FR-07 | EPUBCheck 5.3.0 を CLI で作った EPUB に実行し、エラー・警告 0 件を要求 |
| 再現性 | NFR-03 | 同じ原稿を別ディレクトリで各形式に 2 回変換し、`cmp` でバイト列全体を照合 |
| 入力境界 | NFR-05、09 | 入力サイズ・ノード数の上限と超過を単体テスト。Go の `FuzzRead` を 5 秒実行し、正常に読めた IR と原文範囲を検査 |
| コード品質・依存 | NFR-07、08 | gofmt、go vet、go test、race、Staticcheck v0.8.2、govulncheck v1.10.0 を実行。`go list -m all` の結果を承認済み依存と照合する |

自作原稿と期待値は FumiLoom の M0 試験用に作成した。入力にはマークアップとして解釈すると壊れる文字列 `<青> & 白` も含めた。配布時はリポジトリの MIT License を適用する。仕様・検証器の来歴は [SOURCES.md](SOURCES.md) に記録する。

## CI と結果の読み方

[verify.yml](../.github/workflows/verify.yml) は push と pull request ごとに Ubuntu 24.04 で実行する。Actions をコミット SHA で固定し、トークン権限を `contents: read` に制限する。失敗時は該当ステップのログと対象コミットを確認する。ローカルでも M0 と M1 の両スクリプトを実行する。脆弱性データベースの更新後は同じコミットでも結果が変わりうる。

## M1 書籍単位の受入試験

```sh
python3 scripts/m1_verify.py
```

macOS または Linux で Go、Python 3、EPUBCheck 5.3.0 と `/usr/bin/time` を使用する。検証スクリプトが CLI をビルドし、一時ディレクトリに 12 章の自作原稿『潮待ちの手帳』を生成する。各章に異なる観察文と 32 回の巡回記録がある。章名と観察文の原本は [chapters.tsv](../testdata/m1/chapters.tsv)。原稿と期待値は本プロジェクトのために作成し、リポジトリの MIT License を適用する。

| 対象 | 合格条件 |
| --- | --- |
| UTF-8、Shift_JIS、CP932 | 各入力について strict の validate・inspect と JSON・HTML・EPUB 変換が終了コード 0、診断 0 件 |
| 原文位置 | CRLF の原稿を各文字コードで組み立てながら計算した全ブロック・全インライン（複数行見出しの改行を含む）の元バイト範囲が IR と一致 |
| 意味・書誌 | 大・中・小見出し、段落、明示・暗黙ルビ、改行、特殊文字を、JSON、HTML DOM、OPF の spine をたどった XHTML から順番どおり照合。書名、著者順、言語、識別子、更新日時を照合 |
| 適合性・決定性 | 各入力の EPUBCheck JSON のメッセージ 0 件。三形式とも同じ入力とオプションで別の出力先に生成し、全バイトが一致 |
| 異常系 | 独立した短い警告原稿で未知注記の原文と元バイト範囲を検証。三形式で strict・force が終了コード 3 を返し、既存ファイルの内容を保持。不正・途中で切れた文字列は通常モードでもエラーと原バイト範囲を返す。CP932 拡張の同じ 2 バイトを Shift_JIS が拒否することも検査 |

性能計測は 計時コマンド起動から CLI の EPUB ファイル確定・終了までの経過時間と、CLI プロセスの最大常駐メモリを記録する。適合性を確認済みの入力を使い、三文字コードを交互に各 5 回実行する。毎回の出力を検証済み EPUB の SHA-256 と照合し、時間（ms）と最大 RSS（MiB）の中央値・範囲を表示する。ビルド、EPUBCheck、ハッシュ照合は計時対象外。OS のキャッシュが温まった状態での単一 CLI の参考値であり、性能の合否閾値は設けていない。
