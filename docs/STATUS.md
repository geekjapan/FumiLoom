# M2 Japanese Publishing

対象は M1 基点 `78295ce` からの作業ブランチ `m2/japanese-publishing`。M2-01〜10 の実装、文書、M0/M1 回帰、書籍試験、独立レビューの修正を完了した。品質ゲートと最終コミットのホスト側 CI を通過してから各 Issue を完了にする。最終受入状態・コミット・実行 URL は [Issue #30](https://github.com/geekjapan/FumiLoom/issues/30) に記録する。

- 12 章の自作原稿で三文字コード・縦横・三形式を照合し、18 条件の再生成はすべてバイト一致。EPUBCheck は 6 冊で警告・エラー 0 件。[要求別の証跡・性能値](verification/M2.md)
- macOS Chrome で縦横の文字進行、縦中横、二字下げ、画像、目次遷移を実測した。[表示結果](verification/m2-render.md)
- 残る制約は専用リーダーの改丁・見開き、Windows の実表示、対応プロファイル外の画像、複数ノードをまたぐ縦中横。[M3 への引継ぎ](ROADMAP.md)
- M3 は未着手。次のマイルストーンは承認後に開始する。
