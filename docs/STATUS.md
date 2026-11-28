# M0 Project Foundation

Goal は自作 UTF-8 原稿から共通 IR 経由で EPUB、HTML、JSON を生成し、Issues #1–10 の受入条件を再現できること。最終判定には EPUBCheck と GitHub Actions の成功を含む。

| 段階 | 状態 | 根拠・次の作業 |
| --- | --- | --- |
| M0-01–03 | レビュー中 | ace8e8e の設計と全 Issue を照合。M0 は明示ルビ・中見出しまで |
| M0-04–07 | 実装中 | Reader、Writer、CLI は共通の位置付き IR 契約で並行実装 |
| M0-08–09 | 構築中 | 元の環境には Go 1.26.4 と EPUBCheck 5.3.0、Go module・CI は未整備 |
| M0-10 | 統合待ち | 実 CLI、意味的整合性、strict、再現性、適合性を検証後に完了判定 |

作業ブランチは m0/project-foundation。実装の統合、ローカル検証、承認済みブランチの push、リモート CI、Issue 照合の順に進める。M1 の実装は範囲外。
