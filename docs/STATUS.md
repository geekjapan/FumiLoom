# M5 Production Quality

対象ブランチは `m5/production-quality`、基点は M4 の `9784067`、未公開候補版は `0.1.0-rc.1`。M5-01〜M5-10 の実装・独立レビュー・ローカル検証を完了した。各 Issue の受入結果に最終 SHA の Ubuntu・Windows 回帰 CI と6ネイティブ環境の配布検証を記録し、[M5-09](https://github.com/geekjapan/FumiLoom/issues/59)で候補のハッシュを照合できる。

[要求別証跡](verification/M5.md)に性能、資源上限・並列性、実書籍、fuzz、セキュリティ、読書互換性、配布・SBOMの結果と制約を集約した。次に必要な判断は [maintainer による公開前確認](RELEASE_CHECKLIST.md)。M6 の着手は別途承認を要する。[引継ぎ事項](ROADMAP.md)
