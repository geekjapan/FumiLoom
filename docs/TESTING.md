# FumiLoom の検証

リポジトリのルートで次を実行する。ローカルと GitHub Actions は同じスクリプトを使う。

```sh
scripts/verify.sh
```

Bash、Go、Python 3.8 以降、Java、EPUBCheck 5.3.0 を用意する。EPUBCheck は PATH 上の `epubcheck`、または `EPUBCHECK_JAR` に指定した展開済み配布物の `epubcheck.jar` を使う。スクリプトはバージョンを確認し、警告も失敗にする。CI は W3C のリリース ZIP の SHA-256 を照合して展開する。[EPUBCheck 5.3.0 配布元](https://github.com/w3c/epubcheck/releases/tag/v5.3.0)

検証環境では Go 1.26.12 を指定する。初回のツール取得と脆弱性データベース照会にはネットワークが必要。製品依存とライセンスは [SOURCES.md](SOURCES.md) に記載する。

## M0 回帰試験

| 対象 | 要求 | 検査方法 |
| --- | --- | --- |
| Reader | FR-01、03、04、05 | `reader` のテストで BOM と改行、原バイト位置、空入力、ルビと見出し、未知注記、異常構文の回復を確認 |
| IR と入出力 | FR-06、07、12、NFR-02、05 | IR の型・範囲、異常文字、キャンセル、入出力エラー、CLI の終了コードと既存ファイル保護を Go テストで確認 |
| 3 形式の意味 | FR-04、05、07 | 自作原稿 `testdata/lantern.txt` を実 CLI で変換。JSON はブロックとインライン要素、HTML は本文の子要素、EPUB は OPF の spine が指す XHTML を解析。`scripts/check_outputs.py` の手書きの期待値と照合 |
| 警告と strict | FR-05、12 | 未知注記 `［＃光る］` を 3 形式で可視化し、標準エラーの `unknown-annotation` を確認。strict は終了コード 3 で失敗し EPUB を作成しない |
| EPUB 適合性 | FR-07 | EPUBCheck 5.3.0 を CLI で作った EPUB に実行し、エラー・警告 0 件を要求 |
| 再現性 | NFR-03 | 同じ原稿を別ディレクトリで各形式に 2 回変換し、`cmp` でバイト列全体を照合 |
| 入力境界 | NFR-05、09 | 入力サイズ・ノード数の上限と超過を単体テスト。Go の `FuzzRead` を最低6秒探索し、正常に読めた IR と原文範囲を検査 |
| コード品質・依存 | NFR-07、08 | gofmt、go vet、go test、race、Staticcheck v0.8.2、govulncheck v1.10.0 を実行。`go list -m all` の結果を承認済み依存と照合する |

自作原稿と期待値は FumiLoom の M0 試験用に作成した。入力にはマークアップとして解釈すると壊れる文字列 `<青> & 白` も含めた。配布時はリポジトリの MIT License を適用する。仕様・検証器の来歴は [SOURCES.md](SOURCES.md) に記録する。

## CI と結果の読み方

[verify.yml](../.github/workflows/verify.yml) は push と pull request ごとに Ubuntu 24.04 と Windows Server 2025 で実行する。Actions をコミット SHA で固定し、トークン権限を `contents: read` に制限する。失敗時は該当ステップのログと対象コミットを確認する。ローカルでも M0、M1、M2、M3、M4 の各スクリプトを実行する。脆弱性データベースの更新後は同じコミットでも結果が変わりうる。

## M1 書籍単位の受入試験

```sh
python3 scripts/m1_verify.py
```

macOS または Linux で Go、Python 3、EPUBCheck 5.3.0 と `/usr/bin/time` を使用する。検証スクリプトが CLI をビルドし、一時ディレクトリに 12 章の自作原稿『潮待ちの手帳』を生成する。各章に異なる観察文と 32 回の巡回記録がある。章名と観察文の原本は [chapters.tsv](../testdata/m1/chapters.tsv)。原稿と期待値は本プロジェクトのために作成し、リポジトリの MIT License を適用する。

| 対象 | 合格条件 |
| --- | --- |
| UTF-8、Shift_JIS、CP932 | 各入力について strict の validate・inspect と JSON・HTML・EPUB 変換が終了コード 0、診断 0 件 |
| 原文位置 | CRLF の原稿を各文字コードで組み立てながら計算した全ブロック・全インライン（複数行見出しの改行を含む）の元バイト範囲が IR と一致 |
| 意味・書誌 | 大・中・小見出し、段落、明示・暗黙ルビ、改行、特殊文字を、JSON、HTML DOM、OPF の spine をたどった XHTML から順番どおり照合。書名、著者順、言語、識別子、更新日時を照合 |
| 適合性・決定性 | 各入力の EPUBCheck JSON のメッセージ 0 件。三形式とも同じ入力とオプションで別の出力先に生成し、全バイトが一致 |
| 異常系 | 独立した短い警告原稿で未知注記の原文と元バイト範囲を検証。三形式で strict・force が終了コード 3 を返し、既存ファイルの内容を保持。不正・途中で切れた文字列は通常モードでもエラーと原バイト範囲を返す。CP932 拡張の同じ 2 バイトを Shift_JIS が拒否することも検査 |

性能計測は 計時コマンド起動から CLI の EPUB ファイル確定・終了までの経過時間と、CLI プロセスの最大常駐メモリを記録する。適合性を確認済みの入力を使い、三文字コードを交互に各 5 回実行する。毎回の出力を検証済み EPUB の SHA-256 と照合し、時間（ms）と最大 RSS（MiB）の中央値・範囲を表示する。ビルド、EPUBCheck、ハッシュ照合は計時対象外。OS のキャッシュが温まった状態での単一 CLI の参考値であり、性能の合否閾値は設けていない。

## JPEG の表紙と挿絵

`go test ./resource` で APP1 の長さ、Exif の参照、スキャンの順序・精度、16 件と 17 件の境界、破損時の位置付き診断を検査する。

`python3 scripts/jpeg_verify.py /tmp/fumiloom-jpeg` は Exif 単独、Exif と標準 XMP、プログレッシブの白黒とカラーを表紙と挿絵に使う。EPUBCheck、表紙宣言、元バイトとの一致、Chrome での復号・寸法・表示領域を確認し、指定先に画面を保存する。破損時と容量超過時は新規出力を作らず、`--force` でも既存出力を保つことを確認する。`EPUBCHECK_JAR` と `CHROME` で実行環境を指定できる。[検証用ツール](SUPPLY_CHAIN.md)の Python websockets を使用する。

## M2 書籍単位の受入試験

```sh
python3 scripts/m2_verify.py
# 閲覧用に成果物を残す場合は、新しいディレクトリを指定する。
python3 scripts/m2_verify.py --artifacts /tmp/fumiloom-m2-books
```

全 18 組の意味比較には 12 章・571 ブロックの自作書籍『海辺の信号帳』を使う。表示確認用の短編 2 章を冒頭に収め、観測所ごとの自作文を基にさらに 10 章の巡回記録を組み立てる。各観測所に 24 回分の観測と返答があり、全体で 526 段落・35 見出しを照合する。改ページ・改丁・改段、字下げ・字上げ・地付き、横組み、縦中横、傍点、太字ルビと本文を同じ書籍に収めた。2 枚の 96 × 64 ピクセルの図をインラインとブロックの計 13 か所に掲載する。原稿、手書きの期待値、画像にはこのリポジトリの MIT License を適用する。画像はこの試験用に灯と屋根を幾何図形として描画し、Go 標準ライブラリの image/png と image/jpeg で符号化した。[表示確認用の原稿](../testdata/m2/book.txt)・[10 観測所の原本](../testdata/m2/stations.tsv)・[画像](../testdata/m2/assets/)・[検証スクリプト](../scripts/m2_verify.py)

| 対象 | 検証内容 |
| --- | --- |
| 書字方向・文字コード・出力 | 縦と横それぞれで UTF-8・Shift_JIS・CP932 の CRLF 原稿を strict で validate・inspect。全 18 組で JSON・HTML・EPUB を別名に再生成しバイト一致を検査する |
| 本文・組版 | 原稿を入力文字コードで符号化して独立に求めたバイト位置、文字列、ルビの読み、画像の代替文、ブロック・インラインの組版を照合。HTML・XHTML の要素順、論理方向の余白、方向クラス、傍点・太字・縦中横のスタイルも確認する |
| 章と資源 | JSON の章範囲・目次の階層、HTML の目次・各見出しの ID、EPUB のコンテナーから manifest・spine・nav の順に読んだ章と見出しリンクを照合。章境界の改丁は縦書きで左、横書きで右のページ指定を spine で検査する。画像の個数・代替文・寸法・固定 SHA-256、HTML 埋込と EPUB 格納の実バイトを検査する |
| 出力能力・失敗時保護 | HTML の改丁、HTML/EPUB の改段で位置付き警告を照合し、strict・force 時の終了コード 3 と既存ファイルの保持を確認する。許可 root の省略、欠落、壊れた画像、拡張子偽装、許可外へのリンク、大きさ超過、親パス、URL は通常モードでも拒否する |
| EPUB 適合性 | 3 文字コード × 2 方向で生成した全 6 冊に EPUBCheck 5.3.0 を実行し、各 JSON 報告のメッセージ配列が空であることを検査する |
| 性能 | M1 の固定コミット `78295ce` からビルドした CLI と現在の CLI に同じ 12 章の UTF-8 原稿を渡す。現在の CLI では同じ原稿に 2 枚の画像注記だけを加えた試験も実行する。3 条件を交互に各 5 回実行し、入力・画像・EPUB のバイト数、経過時間、最大 RSS の中央値と範囲を記録する。各条件の再生成物は計測前の同条件の EPUB とハッシュ一致を要求する |

既定の性能測定はローカル Git オブジェクトから M1 ソースを一時ディレクトリに展開するため、M1 のコミットが必要。既に同一コミット・Go 1.26.12 でビルドした実行ファイルを使う場合は `--m1-binary PATH` で指定できる。HTML・EPUB の保持先には `utf-8-vertical.html`、`utf-8-horizontal.epub` などが並ぶ。

GitHub Actions の Ubuntu ジョブは M0、M1 回帰と M2 の全 18 組を検査する。Windows Server 2025 の独立ジョブは `go test -v ./...` とネイティブ CLI ビルドを行い、自作画像 2 枚を含む縦書き EPUB を生成する。各 OS のスキップは verbose ログで確認する。ブラウザーや電子書籍リーダーの表示結果は別途記録する。

## M3 注記付き書籍の受入試験

```sh
python3 scripts/m3_verify.py
python3 scripts/m3_verify.py --artifacts /tmp/fumiloom-m3-books
```

自作書籍『峠の校字帳』は冒頭の短編 2 章と、10 の部屋で 24 刷ずつを照合する記録から成る。12 章・530 ブロックについて各符号化の CRLF 原稿を組み立てる。UTF-8 には「葛」＋ U+E0100 と「か」＋ U+3099 をそのまま置く。Shift_JIS と CP932 は同じ二つの列を自作の外字対応表から解決する。半角の「ｶ」＋「ﾞ」を親文字とするルビは全符号化で直接記述する。原稿、照合用の行、期待値、対応表はこの試験用に作成し、MIT License を適用する。画像外字には M2 で自作した灯の PNG を使う。[原稿](../testdata/m3/book.txt)・[各部屋の場面](../testdata/m3/rooms.tsv)・[対応表](../testdata/m3/gaiji.tsv)・[検証スクリプト](../scripts/m3_verify.py)

| 対象 | 合格条件 |
| --- | --- |
| 全 18 組 | UTF-8・Shift_JIS・CP932、縦書き・横書き、JSON・HTML・EPUB を実 CLI で strict 変換。validate・inspect の診断は 0 件。同じ入力と設定で別名に生成した三形式の全バイトが一致する |
| 意味と原位置 | IR の全ブロック、再帰的なインラインと注記区間を元原稿のバイト範囲で照合。一字ずつに指定した読みとグループ読み、太字・ルビの縦中横、明示改行の割り注、送り仮名・返り点、補助平面の外字、JIS 面区点、IVS、分解した濁音を確認する |
| 表示用の構造と画像 | HTML と OPF spine が指す全章 XHTML で本文順を比較。ルビ親文字・読みの関係、ひとまとまりの縦中横、割り注内の改行・訓点の各要素を確認する。画像外字の代替テキスト、宣言先、埋込・同梱された PNG の SHA-256 が一致する |
| 失敗時保護 | 未解決・曖昧・禁止値の外字、登録のない IVS・配置不正のセレクター、親のない返り点について、通常モードの原文と診断の入力バイト位置を照合する。strict・force の三形式が終了コード 3 を返し既存内容を保持する。書記素の途中を指す参照と、自動割り注の表示近似についても strict の出力保護を確認する |
| EPUB 適合性 | 全 6 冊に EPUBCheck 5.3.0 をかけ、JSON 報告のメッセージ配列が空であることを要求する |
| 性能 | 固定 M2 コミット `2b350f18879d41e910d17e72a775838bf2963423` を一時領域でビルドし、M2 と現在の CLI で同じ UTF-8 の 12 章を変換。M3 注記を含む『峠の校字帳』も別条件で測定する。3 条件を交互に各 5 回計時し、原稿・対応表・画像・EPUB のバイト数、時間と最大 RSS の中央値・範囲、各 EPUB の再生成ハッシュを記録する |

Ubuntu CI は上記全項目、Windows Server 2025 CI は `python scripts/m3_verify.py --books-only` で全 18 組・異常系・EPUBCheck を実行する。性能測定は macOS または Linux の `/usr/bin/time` が対象。測定結果は実行ホストや負荷に依存する。描画の実測は `scripts/m3_render.py` を使う。

## M4 形式間の受入試験

```sh
python3 scripts/m4_verify.py
python3 scripts/m4_offline.py
```

前者は 8 入力（plaintext、aozora、markdown、html、xhtml、json、zip、cbz）を 5 出力（JSON、HTML、EPUB、Markdown、TXT）へ変換する。自作の『波止場の写生帳』に見出し、強調、リンク、箇条書き、引用、コードを収録した。ZIP は原稿の隣の画像を参照する。CBZ は 10 ページ目を 2 ページ目より先に格納し、自然順と画像ハッシュを検査する。本試験の原稿と期待値にはプロジェクトの MIT License を適用し、画像には M2 の自作 PNG・JPEG を再利用する。[原稿](../testdata/m4/)・[検証スクリプト](../scripts/m4_verify.py)

| 対象 | 合格条件 |
| --- | --- |
| 意味と来歴 | 見出しレベル、本文順、リスト項目、強調・リンク、引用、コードを手書きの期待値と比較する。Markdown・HTML・XHTML は UTF-8 に加え Shift_JIS と CP932 の CRLF 原稿でも検査する。IR のテキスト位置は原稿の実バイトで、ZIP の原稿位置はエントリ名と組み合わせて照合する。JSON は転送ファイルより先の原文位置も保持する |
| 再生成と往復 | 全 40 組で出力を別名に再生成し全バイトを比較する。全入力で JSON の再読込時に IR 全体を比較し、画像がある場合はテスト原本と同じバイトを明示 root から供給する。Markdown、HTML、XHTML の構造化原稿を Markdown・HTML へ変換して再入力し、本文の意味を再度照合する |
| 出力能力 | 形式ごとに損失コードの個数と順番を照合し、strict の成否と既存出力の保持を確認する。ルビ・縦中横・割り注・訓点・外字の Markdown と TXT 代替文字列、警告コードと原文バイト位置を検査する |
| 書庫と資源 | CBZ のページ区切り、原エントリ名・範囲、ZIP/CBZ の画像記述子、HTML 内の埋込バイト、EPUB の spine と本文が指す実画像を、既知の SHA-256 と掲載順で照合する。HTML を再入力して埋込画像の同一性も検査する。破損したチェックサム、親ディレクトリを含む名前、大文字小文字の衝突、入力書庫自身への上書きを拒否する |
| EPUB 適合性 | マトリクスの全 8 冊に EPUBCheck 5.3.0 を実行する。性能比較用の共通原稿についても M3・M4 の両 EPUB を検査する。全報告のメッセージ数が 0 であることを要求する |
| 性能 | 固定 M3 コミット `367b67e2264a61b309d272f9712833ca2c0672b7` と M4 で同じ 12 章の UTF-8 青空形式原稿を EPUB に変換する。M4 の Markdown、HTML、ZIP、CBZ も実 CLI で計測し、入力・出力バイト数、経過時間・最大 RSS の中央値と範囲を表示する。各条件を交互に 5 回実行し、全計測出力のハッシュを検査済み EPUB と比較する |

`--artifacts DIR` で新しいディレクトリに原稿・出力・EPUBCheck 報告を残せる。Ubuntu ジョブは性能比較とオフライン試験を含めて実行する。Windows ジョブは `--books-only` で 40 組、異常系、全 8 冊の EPUBCheck を実行する。Markdown・HTML・CBZ のブラウザー表示は `scripts/m4_render.py` で別途確認する。

## Web 小説と EPUB 表紙

M0 と同じ環境で `python3 scripts/web_novel_verify.py` を実行する。[自作原稿](../testdata/web-novel/)で IR、HTML、EPUB の本文・目次・表紙、保存 IR と ZIP からの再生成、警告と strict、画像エラーの元位置を照合し、EPUBCheck のメッセージが 0 件であることを確認する。

## M5 の品質ゲート

通常の CI は `scripts/verify.sh`、M1〜M4 の全書籍試験と `scripts/m5_supply.py audit` を実行する。macOS・Linux のオフライン試験は8入力と並列バッチを扱い、診断や生成物に合成した秘密マーカーが混入していないことを検査する。Linux は外部プロセス・IP ソケット・無関係なファイルの読み込みもトレースする。

長時間 fuzz は開発者が `scripts/fuzz.sh extended` で有限の時間予算を設定して実行する。実書籍の取得は明示的な検証工程に限定する。配布検証は独立した二つのクリーンな checkout とビルドキャッシュで行い、ネイティブランナーでは書庫から取り出した CLI で書籍を生成する。[配布候補](DISTRIBUTION.md)・[M5 検証](verification/M5.md)

## M6 の統合試験

`python3 scripts/m6_verify.py` は CLI、Go 埋め込み、HTTP と MCP の各40経路を実行し、成果物・診断・strict を比較する。HTTP と MCP は外部クライアント用の実ポートと stdio で試験する。`--measure` は macOS/Linux で同一原稿の CLI と REST の処理時間・RSS を測定する。

`scripts/m6_studio.py` は新しい Chrome プロファイルで Studio の実画面を起動する。対応機能の行見出しを同じバイナリの `formats` と照合し、`block-role` の表示を確認する。操作、出力バイト、縦書きプレビュー、画面幅とテーマを照合し、PNG と JSON を保存する。`scripts/m6_offline.py` は macOS の外向きネットワーク禁止、または Linux の接続トレースで Server、Studio、MCP を確認する。CLI の既存オフライン試験は M6 でも実行する。

短時間 fuzz は従来17対象に、ジョブ状態、HTTP アップロード、HTTP アクセス境界、MCP メッセージを追加する。候補 CI は6プラットフォームでパッケージから CLI・REST・MCP を起動し、Studio の HTML・CSS・JS の配信を確かめる。[M6 受入記録](verification/M6.md)
