# M0 Project Foundation

目的: 仕様先行の独立実装を開始し、小さい end-to-end converter で設計を検証する。初期文書はドラフト/ベースラインであり、Issue をレビュー・検証なしに完了扱いしない。

| ID | Task | Dependencies | Acceptance |
| --- | --- | --- | --- |
| M0-01 | Define project vision and scope | — | VISION/README の目的、対象、非対象、成功基準のレビュー |
| M0-02 | Establish independent implementation policy | M0-01 | CLEANROOM/SOURCES/AGENTS、権利・情報境界・証跡・疑義対応の確認 |
| M0-03 | Define functional requirements | M0-01,02 | 要求 ID、優先度、M0/M1 範囲、非機能と診断ポリシーをレビュー |
| M0-04 | Design core architecture | M0-03 | パイプライン、責任境界、依存方向、I/O、安全性、ADR |
| M0-05 | Design canonical document IR | M0-03,04 | 最小型、位置、未知注記、検証、JSON version、例とテスト仕様 |
| M0-06 | Define reader and writer interfaces | M0-04,05 | Go の最小 API、error/diagnostic、context、能力差、I/O 契約 |
| M0-07 | Define CLI specification | M0-03,06 | command/options/exit code/strict、上書き・失敗時挙動 |
| M0-08 | Establish testing strategy | M0-02,03,05,07 | 自作 fixture、要求追跡、適合性・異常系・再現性・Fuzz・権利検証 |
| M0-09 | Bootstrap Go project and CI | M0-02,04,08 | module、選定 Go 版、最小 CLI、gofmt/vet/test CI、依存/ライセンス管理 |
| M0-10 | Implement minimal vertical slice | M0-05〜09 | 自作 UTF-8 の段落・単純ルビ/見出し等の最小範囲を IR → EPUB/HTML/JSON に変換。unknown diagnostic、strict、EPUBCheck、決定性 |

## Suggested execution order

M0-01/02 → M0-03 → M0-04/05 → M0-06/07 → M0-08/09 → M0-10。テスト設計は早期に並行してよい。各 Issue の実装前に関連文書・既存変更を確認し、完了時に受入条件と検証結果を報告する。

## M0 exit checklist

- [x] maintainer が独立実装規約・対象/非対象をレビュー
- [x] 公開仕様の実装に用いる版、出典、利用条件を記録
- [x] 最小 IR とインターフェース契約、CLI、診断の整合性
- [x] Go module/CI が実際に稼働し検証結果が保存されている
- [x] 自作入力から EPUB/HTML/JSON の最小出力が得られる
- [x] EPUBCheck・意味的変換試験・未知注記・異常入力・再現性の検証
- [x] 未解決事項、残余リスク、M1 backlog の整理

各条件に対応する実行結果は [M0 受入記録](verification/M0.md) に示す。
