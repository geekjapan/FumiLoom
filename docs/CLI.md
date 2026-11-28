# FumiLoom CLI

convert、inspect、validate は Go ライブラリの `fumiloom.Convert` を呼び出す。入力形式と変換先は明示する。文字コードの既定値は UTF-8。

```sh
fumiloom convert novel.txt --from aozora --to epub --modified 2024-02-29T12:00:00Z -o novel.epub
fumiloom convert novel.txt --from aozora --to html -o novel.html
fumiloom convert novel.txt --from plaintext --to json -o novel.json
fumiloom inspect draft.sjis --from aozora --encoding shift_jis --title "灯の町" --author "山田" --author "森"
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

入力は通常ファイルに限る。通常ファイルへのシンボリックリンクは使用できる。FIFO やデバイス、ディレクトリは終了コード 1 で拒否する。CLI は open の前後でファイルの種類と同一性を確認する。事前検査と open の間に FIFO に差し替えられると open が待機する場合があるため、入力パスと親ディレクトリを信頼できる場所で実行する。

入力ファイルはコマンドの直後またはオプションの後に 1 つ指定する。`-` で始まるファイル名は全オプションの後に `-- -filename` と指定する。

## オプション

| オプション | 値と動作 |
| --- | --- |
| `--from` | `plaintext` または `aozora`。convert、inspect、validate で必須。 |
| `--to` | convert 専用。`epub`、`html`、`json`。 |
| `--title` | 書名。原稿にも指定がなければ `Untitled`。 |
| `--author` | 著者。指定順で著者一覧を置き換える。複数人はオプションを繰り返す。 |
| `--language` | 言語。英字 2〜3 字と任意の地域コード（ハイフンと英字 2 字）。例は `ja`、`en-US`。既定は `ja`。 |
| `--identifier` | 出版物の識別子。省略時の EPUB は本文 XHTML の SHA-256 から生成する。 |
| `--modified` | 文書の最終更新日時を UTC の `YYYY-MM-DDTHH:MM:SSZ`（年は 0001〜9999）で指定する。JSON は `metadata.modified`、EPUB は `dcterms:modified`、HTML は `<meta name="dcterms.modified">` に記録する。省略すると EPUB は固定値 `1980-01-01T00:00:00Z` を使う。 |
| `--encoding` | `utf-8`（既定）、`shift_jis`、`cp932` のいずれかを指定する。自動判定は行わず、不正・未定義・途中で切れたバイト列は終了コード 3。 |
| `--strict` | 警告を検証失敗として扱う。 |
| `--diagnostics-format` | `text`（既定）または `json`。文書の診断は標準エラー出力に 1 件 1 行で書く。JSON の各行は診断オブジェクト。原文位置を特定できない検証エラーでは `span` を省略する。引数や I/O のエラーはテキスト。 |
| `--force` | convert 専用。既存の通常ファイルの置き換えを許可する。 |

## 原稿の書誌情報

plaintext と aozora の両方で、原稿の先頭に次のヘッダーを置ける。キー名は小文字で指定し、`author` は複数行に書ける。

```text
#!fumiloom
title: 灯の町
author: 山田
author: 森
language: ja
identifier: lantern-town
modified: 2024-02-29T12:00:00Z
#!end
朝の通りに灯がともる。
```

書誌情報は項目ごとに CLI 指定、原稿ヘッダー、既定値の順で決まる。`--author` を 1 回でも指定すると原稿の著者一覧を置き換える。著者・識別子・更新日時のない原稿では IR JSON の該当項目を省略する。EPUB のみ識別子と更新日時に補完値を使う。ヘッダーに不正な値や未知のキー、重複する単一項目、終端の欠落がある場合は本文に残し、`malformed-metadata` を報告する。

Go の `fumiloom.Options` では `Encoding`、`Title`、`Authors`、`Language`、`Identifier`、`Modified` に同じ設定を渡す。文字列のゼロ値では原稿の値を使う。`Authors` が nil なら原稿の著者を使い、空のスライスなら著者を消す。書名・著者・言語・識別子の前後の空白を除去し、適用後に IR の書誌情報を検証する。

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

テキスト診断の `[start,end)` は文字コード変換前の入力内のバイト範囲を表す。開始位置を含み、終了位置は含まない。

M0 の HTML は更新日時を省略し、`metadata-modified-omitted` を返していた。M1 は指定日時を HTML に保存するため、更新日時を指定した正常な原稿も `--strict` で変換できる。未知の注記や変換処理が報告する情報欠落は、引き続き strict で終了コード 3 になる。
