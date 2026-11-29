# FumiLoom M0〜M6 総合受入

| マイルストーン | 根拠 |
| --- | --- |
| M0 | 独立実装規約、CLI、共通 IR、三形式の基本変換。[証跡](M0.md) |
| M1 | UTF-8、Shift_JIS、CP932、基本注記、書誌、原位置、strict。[証跡](M1.md) |
| M2 | 縦横組版、画像、章・目次と資源境界。[証跡](M2.md) |
| M3 | Unicode、外字・IVS、高度なルビ・割り注・訓点、複合組版。[証跡](M3.md) |
| M4 | 8入力・5出力の40変換、23機能の能力表、IR 0.1〜0.5。[証跡](M4.md) |
| M5 | バッチの有界並列、34作品、長時間 fuzz、専用読書機、再現可能候補と供給網。[証跡](M5.md) |
| M6 | 同じ Core を使う CLI・Go・REST・Studio・MCP、ローカル認証、有界ジョブ、クライアントと6環境配布検証。[証跡](M6.md) |

[対応形式と能力表](../FORMATS.md)、[文字コード](../encoding.md)、[高度な注記](../ADVANCED_ANNOTATIONS.md)、[読書機](../READER_COMPATIBILITY.md)、[配布プラットフォーム](../DISTRIBUTION.md)が各対応範囲を定める。候補の完全なコミットと最終 CI は [M6-10](https://github.com/geekjapan/FumiLoom/issues/70) で照合できる。

初回候補 `0.1.0-rc.2` は未署名・未公証。公開前に maintainer が独立実装と権利、公開先・サポート方針、署名・公証の要否、残余リスクを確認する。[公開前チェックリスト](../RELEASE_CHECKLIST.md)・[保守と改善項目](../ROADMAP.md)
