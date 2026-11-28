# M1 Minimum Viable Converter

M1-01〜M1-10 の受入条件を m1/minimum-viable-converter で確認した。UTF-8、Shift_JIS、Windows CP932 の書籍原稿を共通 IR と CLI・ライブラリで扱う。進行中・未着手の M1 タスクおよび重大な blocker はない。

| 変更 | コミット | 確認 |
| --- | --- | --- |
| M0 基点と Issue #11〜20 の受入条件 | 5e72504 | af18041 から分岐。元の M0 全ゲートを別ディレクトリでも実行 |
| 文字コード・位置の写像 | 854f60f | 両二バイト表の全格納位置を独立照合、未定義・切断・上限試験 |
| 書誌・見出し・出力 | 9b2a433 | IR 0.2 と旧 0.1、書誌、ルビと改行を三形式で検査 |
| Reader と回復 | b7d320f | 暗黙ルビ・複数行見出し・ヘッダー・元バイト位置の回帰試験 |
| CLI と Go API | 24b28de | 設定優先順位、strict、致命的エラーと警告の区別、ファイル保護 |
| 書籍試験 | 98c6fbc | 12 章・828 ブロック、9 形式組合せ、書誌・構造・位置とバイト再現性 |
| 契約と引継ぎ | 6e80013 | [GitHub Actions](https://github.com/geekjapan/FumiLoom/actions/runs/46155237431) 成功 |

[受入記録](verification/M1.md) に全 Issue 対応、ローカルログ、EPUBCheck、時間と RSS、制約を記載した。配布時は Unicode データの権利表示が必要。Windows と実機リーダーでの確認は未実施。

次の判断は M2 の開始承認。組版意図・資源参照・ナビゲーションと M1 回帰ゲートの継承を [ROADMAP](ROADMAP.md#m2-への引継ぎ) に記録した。
