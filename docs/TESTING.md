# M0 の検証

リポジトリのルートで次を実行する。ローカルと GitHub Actions は同じスクリプトを使う。

```sh
scripts/verify.sh
```

Bash、Go、Python 3.8 以降、Java、EPUBCheck 5.3.0 を用意する。EPUBCheck は PATH 上の `epubcheck`、または `EPUBCHECK_JAR` に指定した展開済み配布物の `epubcheck.jar` を使う。スクリプトはバージョンを確認し、警告も失敗にする。CI は W3C のリリース ZIP の SHA-256 を照合して展開する。[EPUBCheck 5.3.0 配布元](https://github.com/w3c/epubcheck/releases/tag/v5.3.0)

検証環境では Go 1.26.11 を指定する。初回のツール取得と脆弱性データベース照会にはネットワークが必要。変換 CLI とライブラリは標準ライブラリのみを使用する。

## 受入条件と試験

| 対象 | 要求 | 検査方法 |
| --- | --- | --- |
| Reader | FR-01、03、04、05 | `reader` のテストで BOM と改行、原バイト位置、空入力、ルビと見出し、未知注記、異常構文の回復を確認 |
| IR と入出力 | FR-06、07、12、NFR-02、05 | IR の型・範囲、異常文字、キャンセル、入出力エラー、CLI の終了コードと既存ファイル保護を Go テストで確認 |
| 3 形式の意味 | FR-04、05、07 | 自作原稿 `testdata/lantern.txt` を実 CLI で変換。JSON はブロックとインライン要素、HTML は本文の子要素、EPUB は OPF の spine が指す XHTML を解析。`scripts/check_outputs.py` の手書きの期待値と照合 |
| 警告と strict | FR-05、12 | 未知注記 `［＃光る］` を 3 形式で可視化し、標準エラーの `unknown-annotation` を確認。strict は終了コード 3 で失敗し EPUB を作成しない |
| EPUB 適合性 | FR-07 | EPUBCheck 5.3.0 を CLI で作った EPUB に実行し、エラー・警告 0 件を要求 |
| 再現性 | NFR-03 | 同じ原稿を別ディレクトリで各形式に 2 回変換し、`cmp` でバイト列全体を照合 |
| 入力境界 | NFR-05、09 | 入力サイズ・ノード数の上限と超過を単体テスト。Go の `FuzzRead` を 5 秒実行し、正常に読めた IR と原文範囲を検査 |
| コード品質・依存 | NFR-07、08 | gofmt、go vet、go test、race、Staticcheck v0.8.2、govulncheck v1.10.0 を実行。`go list -m all` で本体に追加モジュールがあれば失敗 |

自作原稿と期待値は FumiLoom の M0 試験用に作成した。入力にはマークアップとして解釈すると壊れる文字列 `<青> & 白` も含めた。配布時はリポジトリの MIT License を適用する。仕様・検証器の来歴は [SOURCES.md](SOURCES.md) に記録する。

## CI と結果の読み方

[verify.yml](../.github/workflows/verify.yml) は push と pull request ごとに Ubuntu 24.04 で実行する。Actions をコミット SHA で固定し、トークン権限を `contents: read` に制限する。失敗時は該当ステップのログと対象コミットを確認する。ローカルの再現手順は同じ `scripts/verify.sh`。脆弱性データベースの更新後は同じコミットでも結果が変わりうる。

検証対象は M0 の入力形式と生成物。ZIP 入力、外部リソース、縦書き、CP932、大規模文書の性能評価は各機能の実装時に試験する。第三者素材の権利確認と公開前の maintainer レビューは [CLEANROOM.md](CLEANROOM.md) に従う。
