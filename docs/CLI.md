# FumiLoom CLI

M0 の CLI は UTF-8 の入力ファイルを読み、Go ライブラリの共通変換経路を呼び出す。入力形式と変換先は明示する。

```sh
fumiloom convert novel.txt --from aozora --to epub -o novel.epub
fumiloom convert novel.txt --from aozora --to html -o novel.html
fumiloom convert novel.txt --from plaintext --to json -o novel.json
fumiloom inspect novel.txt --from aozora --format json
fumiloom validate novel.txt --from aozora --strict --diagnostics-format json
```

## コマンド

| コマンド | 結果 |
| --- | --- |
| convert | `--to` と `-o`（または `--output`）で指定した形式・ファイルに書き込む。 |
| inspect | IR JSON を標準出力に書き込む。`--format json` は省略できる。 |
| validate | 入力と IR を検証し、診断を標準エラー出力に書き込む。 |
| version | Go のビルド情報に基づく版を表示する。版情報がない場合は `(devel)`。 |
| help | 使用方法を表示する。 |

入力ファイルはコマンドの直後またはオプションの後に 1 つ指定する。`-` で始まるファイル名は全オプションの後に `-- -filename` と指定する。

## オプション

| オプション | 値と動作 |
| --- | --- |
| `--from` | `plaintext` または `aozora`。convert、inspect、validate で必須。 |
| `--to` | convert 専用。`epub`、`html`、`json`。 |
| `--encoding` | `utf-8`（既定）。Shift_JIS / CP932 は M1 の検討対象。 |
| `--strict` | 警告を検証失敗として扱う。 |
| `--diagnostics-format` | `text`（既定）または `json`。文書の診断は標準エラー出力に 1 件 1 行で書く。JSON の各行は診断オブジェクト。原文位置を特定できない検証エラーでは `span` を省略する。引数や I/O のエラーはテキスト。 |
| `--force` | convert 専用。既存の通常ファイルの置き換えを許可する。 |

## ファイル保護

convert は出力先と同じディレクトリに一時ファイルを作る。変換、一時ファイルのクローズ、キャンセル確認がすべて成功してから出力を確定する。通常はハードリンクで確定するため、変換中に別プロセスが同名ファイルを作った場合も既存の内容を保つ。ハードリンクを作れないファイルシステムでは終了コード 1 を返す。`--force` は rename によって置き換える。入力と同一のファイル（ハードリンクを含む）、出力先のシンボリックリンク、ディレクトリへの上書きは拒否する。

`--force` は変換開始時と rename の直前に出力先を検査する。最後の検査と rename は別の操作なので、その間に第三者が出力先や親ディレクトリを差し替えられる環境では、検査した対象と実際に置き換える対象が異なる可能性がある。出力先とその親ディレクトリを管理できる場所で使う。

## 終了コード

| コード | 意味 |
| --- | --- |
| 0 | 成功。通常モードでは警告を含む場合がある。 |
| 1 | 入出力エラー、出力先の競合、キャンセルなどの実行失敗。 |
| 2 | CLI 引数・設定エラー。 |
| 3 | 入力または IR の検証失敗、安全制限違反、strict モードの警告。 |

テキスト診断の `[start,end)` は元の UTF-8 入力内のバイト範囲を表す。開始位置を含み、終了位置は含まない。
