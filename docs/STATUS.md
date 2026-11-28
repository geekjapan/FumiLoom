# M0 Project Foundation

M0-01 ～ M0-10 の受入条件を作業ブランチ m0/project-foundation で確認した。自作の UTF-8 原稿を Go ライブラリと CLI の共通経路で処理し、EPUB 3.3、HTML、IR JSON を出力できる。M0 の進行中・未着手タスク、既知の重大な blocker はない。

| 到達点 | コミット | 確認結果 |
| --- | --- | --- |
| Go module と判定条件 | 76a3d6a | go list -m |
| IR と Reader | 309ac53 | 範囲保持、異常系、入力制限、fuzz |
| Writer | dd0c7de | 三形式、エスケープ、EPUBCheck、バイト再現性 |
| ライブラリ・CLI | 35cb4f6 | 同一変換経路、strict、出力保護 |
| 品質ゲート | 548e3b4 | 初回の [GitHub Actions](https://github.com/geekjapan/FumiLoom/actions/runs/46154009941) 成功 |
| 独立レビュー後の修正 | bd0c169 | 通常ファイル検査、更新日時、HTML の損失診断 |
| 設計・来歴・引継ぎ | c4341db | 全修正を含む [GitHub Actions](https://github.com/geekjapan/FumiLoom/actions/runs/46154250664) 成功 |

ローカルでも scripts/verify.sh が成功。EPUBCheck 5.3.0 の警告・エラーは各 0 件。三形式の SHA-256、検証ログ、Issue 別の受入証跡、未検証範囲は [M0 受入記録](verification/M0.md) にまとめた。

M1 の着手は別途承認後。次の設計対象は Shift_JIS/CP932 の位置対応、暗黙ルビと見出し範囲、書誌情報の取り込み。[M1 引継ぎ](ROADMAP.md#m1-への引継ぎ)
