# 外字の読み取りと解決

青空文庫形式の `※［＃説明、コード］` を外字一つとして読み、IR には注記全文、元バイト範囲、説明、指定コード、解決結果と出典を記録する。青空文庫の公開仕様から説明・Unicode・JIS 面区点・頁行番号の区別を参照した。鉤括弧内の読点は説明の一部で、頁・行情報は注記全文に残る。実原稿の「頁-本文-行」と「頁-脚注-行」も出典位置として保持する。Unicode 指定と併記した場合はその Unicode 指定で解決する。以下の例と試験原稿は自作。[青空文庫「外字」](https://www.aozora.gr.jp/annotation/external_character.html)・[注記一覧の CC BY 4.0 表示](https://www.aozora.gr.jp/annotation/)

| 原稿の指定 | 解決規則 |
| --- | --- |
| `※［＃雪の印、U+2744、8-2］` | U+ と 4〜6 桁の十六進数字を読み、❄ に解決する。サロゲート、範囲外、XML 禁止文字、U+0020 未満を拒否する。 |
| `※［＃山、1-27-19］` | JIS X 0213:2004 の面・区・点（面 1〜2、区と点 1〜94）を読む。漢字の第3水準は第1面、第4水準は第2面。区・点の先頭ゼロを許容する。 |
| `※［＃鐘の紋、8-3］` | 利用者表の説明キーに完全一致した場合に解決する。 |
| `※［＃鐘の紋（glyphs/bell.png）入る］` | FumiLoom の画像外字。明示された resource-root と通常の画像検証を使い、IR に相対パスの資源参照を保持する。[画像仕様](RESOURCES.md) |

`--gaiji-policy resolve` が既定。解決した文字列を HTML・EPUB の本文に出し、IR の状態は `resolved`。明示した `preserve` では解決可能な文字外字を注記全文のまま出し、状態は `preserved`。画像は両方で検証して表示する。解決候補が複数ある注記、組み込みと利用者表の不一致は `ambiguous`、不正なコードは `invalid`、対応なしは `unresolved`。これらは通常モードで注記全文を表示し、`gaiji-ambiguous`、`gaiji-invalid`、`gaiji-unresolved` を元バイト位置付きで返す。`--strict` は警告のある出力を確定しない。

外字を置換した後、段落内のルビ親文字と隣接文字を読書順につなぎ、ルビ・組版注記の開始と終了を Unicode 書記素クラスタの境界と照合する。たとえば `※［＃初声、U+1100］《よみ》ᅡ` は置換するとハングル初声と後続の中声が一文字となり、ルビの終了がその途中に入る。通常モードではクラスタに参加した外字を元の注記表記に戻し、読みと出典を保持する。各外字の原文位置に `gaiji-grapheme-boundary` 警告を記録し、strict は出力を確定しない。原表記に戻しても境界が不正な場合、および利用者 Transform または Writer に直接渡した IR が不正な境界を含む場合はエラーになる。改行・画像は文字接続を区切る。

## 面区点の組み込み範囲

既存の Unicode SHIFTJIS.TXT v2.0 の漢字のうち、JIS X 0213 と同一の対応を検証した **第1面16〜84区で同梱表に値がある6,355点** を使用する。それ以外の区点と第2面は利用者表で補える。例として 1-27-19 は「山」、1-84-07 は組み込み対応外。各区94点のうち未定義の穴は保持する。CP932 拡張を面区点へ転用しない。[同梱表の原資料・版・利用条件・ハッシュ](encoding.md)

2026-11-28 に Project X0213 の漢字7ビット符号対応表（2009-05-03、SHA-256 `388ae7822cbf0aecff09b8466dd630ea343673d01a3c7df9d61947ad1ad5b2dd`）と全6,355点を照合し、不一致0件を確認した。区・点からそれぞれ32を加えたGLバイト二つを得て、第1面の対応先と比較する。公開表の利用・改変・再配布は作成者が許諾している。比較のみに使用し、製品に追加するデータはない。[Project X0213 の説明と利用条件](https://x0213.org/codetable/)・[照合元の表](https://x0213.org/codetable/jisx0213-2004-std.txt)

取得済みの参照ファイルを使い、リポジトリのルートで照合を再実行できる。

```sh
python3 - /path/to/jisx0213-2004-std.txt <<'PY'
import hashlib, pathlib, sys
source = pathlib.Path(sys.argv[1]).read_bytes()
assert hashlib.sha256(source).hexdigest() == '388ae7822cbf0aecff09b8466dd630ea343673d01a3c7df9d61947ad1ad5b2dd'
mapping = dict(line.split()[:2] for line in source.decode().splitlines() if line.startswith('3-'))
packed = pathlib.Path('internal/decode/shift_jis.bin').read_bytes()
count = 0
for row in range(16, 85):
    for cell in range(1, 95):
        offset = 2 * ((row - 1) * 94 + cell - 1)
        code = int.from_bytes(packed[offset:offset + 2], 'big')
        if code:
            assert mapping[f'3-{row + 32:02X}{cell + 32:02X}'] == f'U+{code:04X}'
            count += 1
assert count == 6355
print(count, 'matched')
PY
```

## 利用者のローカル対応表

UTF-8 TSV の先頭行に `fumiloom-gaiji-v1`、出典、版、利用条件をタブで区切って記す。以降はキーと値の2列。キーは `name:` と説明の原表記、または `jis:` と面区点。コードが明示された原稿はそのコードで検索する。値は ASCII 空白区切りの Unicode コード1〜16個。元の順序を保ち、正規化しない。次の自作例はタブ区切り。

```text
fumiloom-gaiji-v1	編集部の試験用対応表	1	MIT
name:字形指定	U+845B U+E0100
jis:2-1-1	U+20089
```

この表を使用したノードの `provenance` には出典・版・利用条件と、元ファイルの全バイトから計算した SHA-256 が入る。ソース名・版・利用条件・説明キーの各文字列は1〜256バイト。表全体は1 MiB、8,192件まで。空のキーや値、不正な値、重複キー（ゼロ埋め違いを含む）は設定エラーになる。原稿の指定から表を取得する機能はない。

一つの外字から置換する全コードを一続きの文字列として IVS 検査に渡す。登録済みの基底文字・セレクターはその順序で保持する。未登録の組は `ivs-unregistered`、単独または不適切な位置にある補助異体字セレクターは `ivs-misplaced` として注記の元バイト範囲を報告する。基底文字とセレクターを表の同じ値に記載する。複数の外字注記をまたぐ IVS はこのプロファイルの対象外。

Go では `gaiji.Load(ctx, reader)` で明示したストリームから表を読み、戻り値を `fumiloom.Options.GaijiMap` に渡す。`Options.GaijiPolicy` が空なら resolve。変換では Reader の後、利用者 Transform の前に外字を解決する。表を読み終えた後の変換は表のファイル操作やネットワーク通信を行わない。
