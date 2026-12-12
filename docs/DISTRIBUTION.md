# FumiLoom 配布版の利用

配布版は `0.1.1` です。[GitHub Releases](https://github.com/geekjapan/FumiLoom/releases/tag/v0.1.1) から取得できます。配布物を識別する際には `fumiloom version` に表示される完全なコミット ID も併記する。配布物は Go ランタイムと Studio の UI 資源を含む単体バイナリ。CLI、Server、Studio、MCP をサブコマンドで起動できる。変換時に Go、Java、Python は不要。EPUBCheck は開発時の検証用ツールである。

## 対象と最低条件

| ZIP 名の OS・CPU | ビルドに指定する CPU | OS の前提 |
| --- | --- | --- |
| linux-amd64、linux-arm64 | x86-64 v1、ARMv8.0-A | Linux カーネル 3.2 以上。arm64 ではその CPU をサポートするカーネルが必要 |
| darwin-amd64、darwin-arm64 | x86-64 v1、ARMv8.0-A | macOS 12 以上の Intel Mac または Apple Silicon Mac |
| windows-amd64、windows-arm64 | x86-64 v1、ARMv8.0-A | 対象 CPU に対応する Windows 10 以上または Windows Server 2016 以上 |

上記は Go 1.26 ランタイムの OS 前提。Linux arm64 の最古カーネル、各 OS の最古バージョンにおける全機能の実行は未検証。ファイル確定には同一ディレクトリ内での一時ファイル作成と、選択した確定方式に対応するファイルシステムが必要。試験した OS・CPU とネイティブ起動結果はリポジトリの `docs/verification/M6.md` およびそのコミットの CI に記録する。[Go の最低動作条件](https://go.dev/wiki/MinimumRequirements)・[Go 1.26 の変更](https://go.dev/doc/go1.26#darwin)

## インストールと利用

1. OS と CPU に合う ZIP と同じ候補の `SHA256SUMS` を用意する。Linux は `sha256sum`、macOS は `shasum -a 256`、PowerShell は `Get-FileHash -Algorithm SHA256` で ZIP のハッシュを得て一覧と照合する。提供元の真正性は別途確認する。
2. ユーザーが管理する版別のディレクトリへ展開し、内部のチェックサムでバイナリ・文書を照合する。Unix で展開ツールが実行権限を保存しない場合は `chmod u+x ./fumiloom` を実行する。
3. Unix は `./fumiloom version`、Windows は `.\fumiloom.exe version` で版とコミットを確認する。ヘルプは `help`、対応形式一覧は `formats`。例えば `./fumiloom convert notes.md --from markdown --to epub -o notes.epub` は Markdown 原稿を EPUB に変換する。
4. 更新時は新しい版を隣のディレクトリに展開して確認し、起動パスを切り替える。旧版を残しておけば起動パスを戻せる。アンインストール時は候補を展開したディレクトリと自分で作成した起動用リンクを削除する。原稿や生成した書籍はそれぞれの保存場所で管理する。

## ローカルサービスの起動

- `fumiloom serve --listen 127.0.0.1:0 --token-file ./server.token` で REST API を起動する。標準出力に表示するループバック URL をクライアントに使う。Bearer トークンは指定した新規ファイルから読み、有効なサービスへのアクセスを認める利用者に限り扱わせる。
- `fumiloom studio --listen 127.0.0.1:0 --token-file ./studio.token` を起動し、表示された URL をブラウザーで開く。トークンファイルの値を Studio の入力欄に貼り付ける。
- MCP クライアントでは `fumiloom mcp --input-root ./manuscripts --output-root ./results` を stdio 接続の子プロセスとして起動する。読み込み用と書き込み用に用意した別々のディレクトリを指定する。

## 開発者による再生成

固定コミットのクリーンな checkout と Go 1.26.12、Git、Python 3.9 以上を使用する。対象コミット内のスクリプトを以下のように実行すると、検証済みの候補を書き出す。出力ディレクトリは新規に指定する。

```sh
python3 scripts/m5_dist.py --output ../fumiloom-candidate
```

`--target linux-amd64` のように対象を限定できる。`--require-native` を付ける場合は実行環境と一致する1ターゲットを指定する。汚れた作業ツリーの変更はビルドに使われない。検証は同一コミットの独立した2つの checkout と空の Go ビルドキャッシュを使用する。CGO を無効化し、`-trimpath`、`-buildvcs=false`、`-mod=readonly`、空 build ID と版・コミットの linker 設定を適用する。ZIP は名前順・無圧縮・1980-01-01 00:00:00・固定 Unix 権限で生成する。

6つの ZIP に単体バイナリ、MIT LICENSE、利用説明書、第三者権利表示、Go と Unicode の権利文書、SPDX SBOM、ビルド来歴、内包ファイルのチェックサムを格納する。外側の `candidate.json` と `SHA256SUMS` は各バイナリと ZIP の照合に使用する。照合対象と同じコミットにそのハッシュを書き戻すとコミット ID が変わるため、最終コミットのハッシュは CI ログと生成先にも残す。

GitHub の標準ランナーで公開リポジトリ用の候補検証を行う。各 OS・CPU で2回ビルドし、ZIP から取り出した実行ファイルで版・形式・単体 CLI の日本語 EPUB 変換を確認する。同じバイナリのループバック REST と stdio MCP から生成した EPUB を CLI とバイト単位で照合し、Studio の埋め込み HTML、CSS、JavaScript を取得する。ブラウザーでの Studio の表示・操作は別の受入試験で確認する。ジョブの権限は contents read。配布用署名、公証、鍵による attestation は公開前の maintainer 判断事項。Apple Silicon の Go linker による実行用 ad-hoc 署名には配布者証明書が付かない。[検証ランナー](https://docs.github.com/en/actions/reference/runners/github-hosted-runners)

6ターゲットの CI 完了後、読み取り権限のある GitHub CLI で `python3 scripts/m5_compare_ci.py ../fumiloom-candidate RUN_ID` を実行する。同一コミットの各ネイティブジョブで生成した2組のハッシュ、ローカルの ZIP、ZIP から読み取った実行ファイルがすべて一致した場合に、ジョブ URL と SHA-256 を JSON で出力する。
