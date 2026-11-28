# M5 の fuzz と故障注入

短時間試験は `scripts/verify.sh` が `scripts/fuzz.sh short` を呼び出す。各ターゲット名が実在することを確認し、Go の回数指定で探索し、seed 照合終了から最終統計までの実測を対象ごとに最低6秒確保する。各ラウンドの失敗をそのまま返し、成功したラウンドだけを累計する。リリース候補の評価では `GOMAXPROCS=2 scripts/fuzz.sh extended` を明示的に実行する。各対象の探索は60秒、ワーカー1、テストプロセスのタイムアウトは5分。Go が失敗入力を保存した際は、失敗を修正し小さな回帰試験で再確認する。

## 故障注入の契約

| 試験 | 保持する動作 |
| --- | --- |
| `TestInterruptedInputPreventsOutput` | 8 Reader それぞれで通常のバイトを読んだ直後に読取エラーを注入する。呼び出し側が元のエラーを識別でき、出力には0バイトしか書かれない。 |
| `TestOutputFaultKeepsPreviousFile` | 一時ファイルへの部分書込みの直後に書込みエラーを返す場合と、閉じた一時ファイルの最終 close が失敗する場合に、既存成果物の全バイトを保持し一時ファイルを回収する。 |
| `TestInterruptedProcessKeepsPreviousFile` | 試験用サブプロセスが一時ファイルに部分書込みした時点で終了する。終了コードと元入力・既存出力の内容を照合する。 |
| `TestUnpublishedOutput` | 出力確定前のキャンセルと、他の書き手が出力先を先に確定した場合を検査する。 |
| `FuzzCBZ` | 自作 PNG を種にファイル名・画像内容を変異させる。受理した1ページの画像、原エントリ名、元バイト範囲を照合する。 |
| `FuzzBatchState` | 有界並列処理のジョブ状態を検査する。詳細はバッチ仕様・テストに記載する。 |

時間予算による探索で、全入力やすべてのスケジュールを網羅した保証はない。OS による強制終了時には、確定前の一時ファイルが残ることがある。

## 途中で発生した失敗

CBZ の初回探索は24.48秒で fixture 生成エラーを検出した。末尾がスラッシュのディレクトリエントリにデータを書いていたため、試験側でディレクトリの本文を空にした。Go が最小化した入力を保存し、同一入力の再試験と60秒の再探索に成功した。[回帰入力](../../archiveinput/testdata/fuzz/FuzzCBZ/bdcde056fcc2430f)

中間コミット `e1582bc` の Ubuntu は Markdown の5秒試験で69,344件を実行後、6.02秒で `context deadline exceeded` を返した。失敗入力・panic・アサーション位置の報告はなかった。対象は期限のない context を使う。固定版 Go の fuzz coordinator が時間制限を設定する際の既報事象と整合するが、当該実行のスケジューリングは復元できない。中間 CI は失敗として記録し、後続コミットで60秒の独立した Markdown 探索を実施した。[失敗した CI](https://github.com/geekjapan/FumiLoom/actions/runs/46160197261)・[Go の upstream Issue](https://github.com/golang/go/issues/75804)

同じ終了症状が `e4037e1` の PublishingRead でも281,035件の探索後に発生した。短時間ゲートは Go の時間制限による終了を使わず、実行回数で正常終了するラウンドを実測する方式に変更した。合否には子プロセスの終了状態、実行件数と最低探索時間をすべて要求する。[途中のログ](https://github.com/geekjapan/FumiLoom/actions/runs/46160914459)

## ローカル実行記録

macOS 27.2.1 arm64（Mac16,11）、Go 1.26.11。各対象1ワーカー、GOMAXPROCS=2 で、ローカルで最大3対象を並行して実行した。17対象すべての60秒探索が成功し、合計 14,402,573 件を実行した。新規探索入力は Go が内部カバレッジを広げたと判定したもの。手元の既存 seed/cache も使用するため件数は環境に依存する。[対象別の終了ログ抜粋](m5-fuzz.txt)

先に作業ブランチ上で探索を開始し、原稿解析・外字処理の修正後はコミット `04022cf` のクリーンなソースで該当するターゲットを再実行した。バッチは設定検証・エラー分類更新後の `6abecd4` でも再探索した。表には対象ごとの採用した1回のみを計上した。初回の失敗・修正前の探索・PR 向けの短時間探索は件数に含めない。テスト経過秒には seed 収集・終了処理を含む。

| 対象 | 実行件数 | 新規探索入力 | テスト経過秒 |
| --- | ---: | ---: | ---: |
| reader/FuzzRead | 247,460 | 1 | 61.106 |
| reader/FuzzReadEncoded | 5,225 | 0 | 61.089 |
| internal/decode/FuzzDecode | 890,048 | 2 | 61.252 |
| reader/FuzzPublishingRead | 24,297 | 0 | 61.041 |
| document/FuzzDocument | 2,690,855 | 6 | 60.337 |
| resource/FuzzResource | 145,390 | 2 | 61.286 |
| internal/grapheme/FuzzGrapheme | 2,313 | 0 | 60.356 |
| internal/decode/FuzzClusterOffsets | 21,243 | 0 | 61.228 |
| reader/FuzzAdvancedInline | 745,264 | 3 | 61.102 |
| gaiji/FuzzGaiji | 884,079 | 2 | 61.261 |
| reader/FuzzMarkdown | 8,207 | 3 | 61.329 |
| reader/FuzzMarkup | 8,916 | 3 | 61.001 |
| reader/FuzzReadIRJSON | 4,793 | 1 | 60.468 |
| archiveinput/FuzzRead | 2,419,832 | 3 | 61.242 |
| document/FuzzMultiformatIR | 3,260,124 | 24 | 60.299 |
| archiveinput/FuzzCBZ | 1,372,333 | 53 | 61.257 |
| ./FuzzBatchState | 1,672,194 | 4 | 60.162 |
