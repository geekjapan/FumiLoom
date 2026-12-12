# FumiLoom CLI

convert、inspect、validate は Go ライブラリの `fumiloom.Convert` を呼び出す。入力形式と変換先は明示する。単体のテキスト原稿は既定で UTF-8、IR JSON は UTF-8 のみ。ZIP 内の原稿は文字コードの指定が必須。

```sh
fumiloom convert novel.txt --from aozora --to epub --modified 2024-02-29T12:00:00Z -o novel.epub
fumiloom convert novel.txt --from aozora --to html -o novel.html
fumiloom convert novel.txt --from plaintext --to json -o novel.json
fumiloom inspect draft.sjis --from aozora --encoding shift_jis --title "灯の町" --author "山田" --author "森"
fumiloom convert illustrated.txt --from aozora --writing-mode vertical --resource-root images --to epub -o illustrated.epub
fumiloom inspect novel.txt --from aozora --gaiji-map local-gaiji.tsv --gaiji-policy resolve
fumiloom validate novel.txt --from aozora --strict --diagnostics-format json
fumiloom formats
fumiloom convert draft.zip --from zip --entry book/chapter.md --entry-format markdown --encoding utf-8 --to epub -o chapter.epub
fumiloom convert pages.cbz --from cbz --to html -o pages.html
fumiloom convert saved.json --from json --resource-root images --to txt -o book.txt
```

## コマンド

| コマンド | 結果 |
| --- | --- |
| convert | `--to` と `-o`（または `--output`）で指定した形式・ファイルに書き込む。 |
| inspect | IR JSON を標準出力に書き込む。`--format json` は省略できる。 |
| validate | 入力と IR を検証し、診断を標準エラー出力に書き込む。 |
| formats | 利用可能な Reader と Writer の形式名、能力、文字コード、画像資源の扱いを JSON で標準出力に書き込む。 |
| version | Go のビルド情報に基づく版を表示する。版情報がない場合は `(devel)`。 |
| help | 使用方法を表示する。 |

入力は通常ファイルに限る。通常ファイルへのシンボリックリンクは使用できる。FIFO やデバイス、ディレクトリは終了コード 1 で拒否する。CLI は open の前後でファイルの種類と同一性を確認する。事前検査と open の間に FIFO に差し替えられると open が待機する場合があるため、入力パスと親ディレクトリを信頼できる場所で実行する。

入力ファイルはコマンドの直後またはオプションの後に 1 つ指定する。`-` で始まるファイル名は全オプションの後に `-- -filename` と指定する。

## オプション

| オプション | 値と動作 |
| --- | --- |
| `--from` | `plaintext`、`aozora`、`markdown`、`html`、`xhtml`、`json`、`zip`、`cbz`。convert、inspect、validate で必須。 |
| `--to` | convert 専用。`epub`、`html`、`json`、`markdown`、`txt`。 |
| `--title` | 書名。原稿にも指定がなければ `Untitled`。 |
| `--author` | 著者。指定順で著者一覧を置き換える。複数人はオプションを繰り返す。 |
| `--language` | 言語。英字 2〜3 字と任意の地域コード（ハイフンと英字 2 字）。例は `ja`、`en-US`。既定は `ja`。 |
| `--identifier` | 出版物の識別子。省略時の EPUB は書名、著者の順序と名前、本文 XHTML、画像のハッシュから SHA-256 で生成する。 |
| `--modified` | 文書の最終更新日時を UTC の `YYYY-MM-DDTHH:MM:SSZ`（年は 0001〜9999）で指定する。JSON は `metadata.modified`、EPUB は `dcterms:modified`、HTML は `<meta name="dcterms.modified">` に記録する。省略すると EPUB は固定値 `1980-01-01T00:00:00Z` を使う。 |
| `--entry` / `--entry-format` | ZIP 内の原稿を相対パスと入力形式で指定する。ZIP は両方と `--encoding` が必須。 |
| `--encoding` | `utf-8`（既定）、`shift_jis`、`cp932` のいずれかを指定する。自動判定は行わず、不正・未定義・途中で切れたバイト列は終了コード 3。 |
| `--web-novel` | 青空文庫入力で[Web 小説の注記と表紙](WEB_NOVEL.md)を有効にする。既定は無効。 |
| `--writing-mode` | 本文の既定の書字方向。横書きは `horizontal`（既定）、縦書きは `vertical`。原稿の部分的な方向指定を保持する。 |
| `--resource-root` | 原稿が参照できる画像ディレクトリ。convert、inspect、validate 共通。画像のパスはこのディレクトリに対する相対パスで指定する。 |
| `--gaiji-policy` | `resolve`（既定）または `preserve`。解決できる文字外字を置換するか、原注記を表示するか指定する。 |
| `--gaiji-map` | 明示した UTF-8 TSV 通常ファイルを外字解決に使用する。書式・出典・上限は[外字仕様](GAIJI.md)を参照。 |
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

## 画像と出力形式の診断

たとえば原稿の `［＃試験画像（plates/window.png）入る］` を `--resource-root images` で変換すると、`images/plates/window.png` を読み込む。画像を参照する原稿には許可ディレクトリが必要で、省略すると通常モードでも終了コード 3 になる。出力先を確定する前に、参照パス、画像形式、サイズと実寸を検証する。inspect と JSON 出力には相対パス、メディア型、SHA-256、実寸を記録する。画像バイト自体は EPUB または HTML に格納する。

Go では `Options.WritingMode` に書字方向を指定する。省略時は原稿が指定する書字方向を使い、テキスト原稿に指定がなければ横書き。IR JSON では保存された書誌情報、書字方向、外字の解決来歴を引き継ぐ。`resource.OpenRoot` が返すハンドルを `Options.Resolver` に渡し、使用後に呼び出し元で閉じる。変換処理はすべての Transform を適用した後で画像を解決する。validate は入力と画像を検証し、convert はさらに出力形式に固有の組版上の欠落を診断する。たとえば HTML の改丁は改ページとして出力し、位置付き警告を返す。`--strict` では警告のある出力を確定しない。

## アーカイブ入力

ZIP の画像は指定した原稿の親ディレクトリを基準に、同一アーカイブ内から読み込む。CBZ は画像をページとして扱う。`--resource-root` は両形式で指定できない。CBZ では原稿・文字コードのオプションも指定できない。Go の ZIP 呼び出しには `Options.Entry`、`EntryFormat`、`Encoding` を渡す。診断に `source` がある場合、位置はそのエントリ内のバイト範囲を表す。

## ファイル保護

convert は出力先と同じディレクトリに一時ファイルを作る。変換、一時ファイルのクローズ、キャンセル確認がすべて成功してから出力を確定する。通常はハードリンクで確定するため、変換中に別プロセスが同名ファイルを作った場合も既存の内容を保つ。ハードリンクを作れないファイルシステムでは終了コード 1 を返す。`--force` は rename によって置き換える。原稿、指定した外字対応表または変換で読み込んだ画像と同一のファイル（ハードリンクを含む）、出力先のシンボリックリンク、ディレクトリへの上書きは拒否する。

`--force` は変換開始時と rename の直前に出力先を検査する。画像については、読み込み時に開いた実ファイルと rename 直前の出力先を照合する。最後の検査と rename は別の操作なので、その間に第三者が出力先や親ディレクトリを差し替えられる環境では、検査した対象と実際に置き換える対象が異なる可能性がある。出力先とその親ディレクトリを管理できる場所で使う。

## 終了コード

| コード | 意味 |
| --- | --- |
| 0 | 成功。通常モードでは警告を含む場合がある。 |
| 1 | 入出力エラー、出力先の競合、キャンセルなどの実行失敗。 |
| 2 | CLI 引数・設定エラー。 |
| 3 | 入力または IR の検証失敗、安全制限違反、strict モードの警告。 |

テキスト診断の `[start,end)` は文字コード変換前の入力内のバイト範囲を表す。開始位置を含み、終了位置は含まない。

M0 の HTML は更新日時を省略し、`metadata-modified-omitted` を返していた。M1 は指定日時を HTML に保存するため、更新日時を指定した正常な原稿も `--strict` で変換できる。未知の注記や変換処理が報告する情報欠落は、引き続き strict で終了コード 3 になる。

## M5 のバッチと配布識別

`batch` は同じ変換経路で複数原稿を変換し、ジョブ順の JSON レポートを標準出力に書く。`--timeout` は Go の duration 形式で指定する。単一変換またはバッチ全体に適用され、キャンセル・時間切れで確定前の出力を取り消す。時間が経過しても呼び出し側のブロック中の I/O が返るまで中断できない場合がある。[バッチ仕様](BATCH.md)

配布版の `version` は `fumiloom 0.1.1 <commit>` 形式。版とソースコミットを確認できる。[配布手順](DISTRIBUTION.md)

## M6 のローカルサービス

`fumiloom serve --token-file FILE` は認証付き REST API を起動し、`fumiloom studio --token-file FILE` は同じ API とブラウザ画面を起動する。標準出力に資格情報を除いた URL を1行書く。既定は IPv4 ループバックの空きポート。`--listen '[::1]:0'` で IPv6 を選べる。トークンファイルには自分だけアクセスできるディレクトリ内の未使用パスを指定する。画面への入力時は token を貼り付け、URL に含めない。

`fumiloom mcp --input-root DIR --output-root DIR` は stdio MCP を起動する。入出力を別々の既存ディレクトリに限定する。[Studio](STUDIO.md)・[MCP](MCP.md)
