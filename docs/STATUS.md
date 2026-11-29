# M6 Ecosystem

M6 の実装・受入ブランチは `m6/ecosystem`。M5 の固定基点 `acb4a9b` から、Application Service、ループバック REST、Studio、stdio MCP とクライアント例を統合した。[要求と受入条件](M6_BACKLOG.md)

[要求別証跡](verification/M6.md)と[総合受入](verification/FINAL_ACCEPTANCE.md)に実行結果、既知の制約、保守事項を整理した。M6 受入コミット `45a123e` の CI と `0.1.0-rc.2` 全6候補のハッシュは [#69](https://github.com/geekjapan/FumiLoom/issues/69)・[#70](https://github.com/geekjapan/FumiLoom/issues/70) の受入結果で照合する。

初回公開前のレビューを受け、MCP の停止時の片付けと REST の拒否時の接続処理を更新した。公開時に選ぶコミットの CI と配布ハッシュを照合する。正式版 `0.1.0` の配布情報は [GitHub Releases](https://github.com/geekjapan/FumiLoom/releases) と [リリースノート](RELEASE_NOTES.md) を参照。
