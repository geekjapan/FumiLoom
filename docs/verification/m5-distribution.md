# 配布候補の検証

M5 の最初の統合候補 `334583358b2310cab24496529fe3250b6ed051b5` で Go 1.26.11 による独立した12回のコールドビルドを行い、macOS arm64 から6ターゲットのバイナリ・ZIPをそれぞれ2回生成した。各ペアでバイトが一致した。GitHub の6ジョブでもターゲットごとに2回クリーンビルドし、ZIP から取り出した CLI で版・コミット、8入力形式、日本語 Markdown から EPUB への変換と本文を確認した。[試行時の CI](https://github.com/geekjapan/FumiLoom/actions/runs/46160059112)

| ターゲット | ネイティブ環境 | パッケージ版で試した操作 |
| --- | --- | --- |
| linux-amd64 | Ubuntu 24.04 x64 | version・formats・convert・日本語 EPUB 本文 |
| linux-arm64 | Ubuntu 24.04 arm64 | 同上 |
| darwin-amd64 | macOS 15 Intel | 同上 |
| darwin-arm64 | macOS 15 Apple Silicon、ローカルの macOS 27.2.1 arm64 | 同上 |
| windows-amd64 | Windows Server 2025 x64 | 同上 |
| windows-arm64 | Windows 11 arm64 | 同上 |

ホストを横断して比較すると、初回の6バイナリはすべて一致した。2つの Windows ZIP はメンバー名の並び順だけが違い、他の4 ZIP は一致した。ローカル ZIP を Windows の大小文字を無視する順序に並べ替えると、各 Windows ジョブの ZIP ハッシュを正確に再現できた。メンバーの名前文字列で直接ソートし、書き込み後に順序を検査する回帰試験を加えた。

最終配布候補の SHA-256 とネイティブ CI は [M5-09 の受入結果](https://github.com/geekjapan/FumiLoom/issues/59) に記録する。ローカルに保持する `candidate.json` と各 ZIP の `provenance.json` もビルド元を示す。[生成・照合の再実行手順](../DISTRIBUTION.md)

最低対応 OS 上の全機能、署名・公証後のインストール、パッケージ管理システムへの登録は未検証。公開版での真正性の判断には maintainer による提供元・配布方法の承認が必要。
