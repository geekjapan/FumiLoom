# M3 Advanced Annotations

M2 基点 `2b350f1` から分岐した `m3/advanced-annotations` で M3-01〜10 の実装・独立レビュー・修正を完了した。高度な構造には IR 0.4 を使用し、既存の 0.1〜0.3 を受け付ける。[仕様と設計判断](adr/0005-advanced-annotations.md)

12章・530ブロックの自作原稿で3文字コード・縦横・3形式を確認した。全18条件の出力がバイト単位で再現し、6冊すべて EPUBCheck のメッセージ0件。Chrome で縦横の複合ルビ、割り注、訓点、縦中横、IVS 字形を実測した。[要求別証跡・性能](verification/M3.md)・[実表示](verification/m3-render.md)

M3 の受入完了は最終コミットの Ubuntu・Windows 両 CI の成功後、Issue #31〜#40 に SHA と実行 URL を記録して確定する。[最終受入 Issue](https://github.com/geekjapan/FumiLoom/issues/40)

未検証範囲は Windows の実描画、専用 EPUB リーダーでのページ送り・フォント差。M4 は未着手。[引継ぎ事項](ROADMAP.md)
