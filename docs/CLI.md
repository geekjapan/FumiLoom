# CLI specification (proposed)

CLI は Go ライブラリを薄く包み、独自の変換ロジックを持たない。以下は M0-07 の開始案。

```sh
fumiloom convert novel.txt --from aozora --to epub -o novel.epub
fumiloom convert novel.txt --from aozora --to html -o novel.html
fumiloom convert novel.txt --from plaintext --to json -o novel.json
fumiloom inspect novel.txt --from aozora --format json
fumiloom validate novel.txt --from aozora
fumiloom convert novel.txt --from aozora --to epub --strict -o novel.epub
```

## Commands

| Command | Behavior |
| --- | --- |
| convert | decode, parse, transform, validate, write |
| inspect | IR と解析情報を JSON で出力する（初期は stdout） |
| validate | 入力構文と IR の検証、診断のみ。成果物を生成しない |
| version / help | ツール版・利用方法 |

## Options

- --from: plaintext / aozora（初期）。形式推定は後続課題。
- --to: epub / html / json（初期）。出力形式の推定規則は M0-07 で確定。
- -o / --output: 出力パス。convert は初期は明示的な出力先を要求する。
- --encoding: utf-8 / shift_jis 等。CP932 と区別し、正確な選択肢はデコーダ設計で確定。
- --strict: 回復可能な Warning も失敗扱い。
- --force: 明示的な上書き許可。未指定時は既存出力を保護する。
- --diagnostics-format: text/json（候補）。機械可読診断は stderr、成果物と混ぜない。
- 将来: メタデータ、組版設定、リソース root、バッチ入力等。

## Exit status (initial proposal)

| Code | Meaning |
| --- | --- |
| 0 | 成功（通常モードでは Warning を含み得る） |
| 1 | 実行・変換エラー（I/O、内部エラー等） |
| 2 | CLI 引数・設定エラー |
| 3 | 入力/IR/出力能力の検証失敗、strict 警告、入力安全制約違反 |

実装前に曖昧な分類を確定する。エラー時に成功成果物を確定しない。診断にはコード、重大度、ソース位置、必要に応じ出力形式を含む。終了コードと診断は CLI テストで固定する。
