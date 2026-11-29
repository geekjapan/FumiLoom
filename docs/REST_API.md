# ローカル REST API v1

`fumiloom serve --listen 127.0.0.1:0 --token-file PATH` は作業用のループバック HTTP サーバーを起動する。PATH は自分だけがアクセスできる既存ディレクトリ内の新しいファイル名。起動時に出力された URL をクライアントに設定し、ファイル内のトークンを Authorization ヘッダーの Bearer 値に渡す。終了は Ctrl+C。Studio は同じ API を利用する。クライアント実装は `examples/` を参照。[OpenAPI 3.1](openapi.json)

## 要求と結果

- `GET /v1/formats` は `readers` と `writers` を返す。`GET /v1/version` は `version` を返す。API v1、製品版、IR スキーマ版は独立して識別する。
- `POST /v1/validate` と `POST /v1/inspect` は同期要求。結果は `diagnostics` と `total`、失敗時には `error_code`、inspect が成功したときは `document` に IR JSON を返す。先頭50件の診断と全件数を返す。inspect の IR 出力は4 MiBまで。同期要求はアップロード開始から60秒で期限切れとなり、HTTP 書込期限に達する前に504を返す。
- `POST /v1/jobs` は入力を保管後に202とジョブを返す。受理済みのジョブはクライアントの切断後も実行する。`GET /v1/jobs/{id}` で状態を取得し、`POST /v1/jobs/{id}/cancel` と `DELETE /v1/jobs/{id}` で取消・終了済みジョブの削除を行う。
- 診断は `GET /v1/jobs/{id}/diagnostics?offset=0&limit=50`。limit は1〜100、既定50。offset は0以上。応答の total は診断全件数。保管上限を超えた末尾には空配列を返す。位置は元原稿内の UTF-8 等のバイト範囲を開始以上・終了未満で表す。
- `GET /v1/jobs/{id}/artifacts` は空または1要素の配列を返す。成功済み成果物のみ `GET /v1/artifacts/{id}` で取得できる。応答の Content-Type、Content-Length、Content-Disposition、Content-Digest で種別・長さ・ダウンロード・SHA-256 を確認できる。Content-Digest は `sha-256=:BASE64:`、ジョブの `artifact.sha256` は16進表記。HTML も添付として提供する。

## アップロード

3つの POST には同じ multipart/form-data エンベロープを使う。

| フィールド | 内容 |
| --- | --- |
| `options` | 設定オブジェクトの JSON テキスト。1件必須。 |
| `manuscript` | 変換する原稿の元バイト列。1件必須。 |
| `asset:図版/表紙.png` | バイナリ資源。コロン以降が原稿中の論理参照名。 |
| `gaiji_map` | 明示選択した外字対応表の元バイト列。任意の1件。 |

パートの filename は保存先に使わない。同名フィールドと不明な項目は拒否する。設定の項目には `from`（8入力形式のいずれか）、`to`（ジョブに必須）、`encoding`、`title`、`authors`、`language`、`identifier`、`modified`、`writing_mode`、`strict`、`gaiji_policy`、`entry`、`entry_format` を利用できる。書庫での原稿名は entry に論理名を指定する。書庫の画像は書庫自身から取得する。

HTTP 本文全体は81 MiBと256 KiBまで。原稿は書庫48 MiB、その他8 MiBまで。外字表は1 MiBまで、設定は16 KiBまで。画像は128件以下、各8 MiB以下、合計32 MiB以下。multipart の受信時に権限制限付きの一時ファイルを最大2件使う。ジョブの受付は受信後に判定し、受理を拒否された場合も要求終了時に一時ファイルを削除する。この領域はジョブの入力保管容量とは別に上限を適用する。正常終了前に強制終了された場合、OS の一時ディレクトリに `fumiloom-upload-*` が残ることがある。

## 信頼境界とエラー

起動時には数値の IPv4 または IPv6 のループバックとポートを指定する。接続先と厳密に一致する Host、Origin がある場合は同一オリジンを要求する。ブラウザから送られる Sec-Fetch-Site が cross-site または same-site の要求も拒否する。認証には Bearer ヘッダーを使用する。REST と成果物に Cookie やクエリ認証は使わない。CORS の許可は付与しない。同一の有効トークンを持つ1利用者の操作範囲に全ジョブが含まれる。

新規接続は同時に32以下、ヘッダーは net/http の16 KiB設定、ヘッダー読取3秒、全体読取30秒、書込90秒（ダウンロード30秒）、アイドル15秒。アクセス境界または認証で拒否した接続は、401または403の応答後に閉じる。終了時は要求の取消と最大5秒の HTTP 終了待ちを行う。変換の予算と成果物の保管は Application Service が別に管理する。

失敗応答は汎用 `error_code` を返す。400は要求の誤り、401は認証、403はアクセス境界、404は未対応のメソッド・URI、存在しない ID または保持期限切れ、408は要求の取消、409は状態の衝突、413は容量超過、422は文書不正または strict 警告、429は容量・同時処理枠の不足、500は処理失敗、503はサービス終了、504は期限切れ。429は `Retry-After: 1` を伴う。文書の入力・組版・変換損失に関する詳細は共通診断を参照する。
