# mail2line

Postfix の `alias` 経由で受信したメールを LINE Messaging API へ転送する Go 製ツールです。
データベースは使用せず、設定・状態はすべてローカルファイルシステムで管理します。

仕様詳細はリポジトリ内の仕様書ドラフトに準拠しています。本 README は実装上の決定事項と運用手順をまとめたものです。

---

## 1. ビルド

```sh
go build -o mail2line .
sudo install -m 0755 mail2line /usr/local/bin/mail2line
```

最低 Go バージョン: 特になし(開発時 1.25 を使用)。

依存ライブラリ:
- `gopkg.in/yaml.v3` — YAML パース
- `github.com/jaytaylor/html2text` — HTML→テキスト変換
- `golang.org/x/net/html/charset` — メールヘッダ・本文の charset デコード

---

## 2. 配置と権限

| パス | 用途 | 権限 |
|---|---|---|
| `/etc/mail2line/config.yaml` | 設定 (credential を含む) | `0600` |
| `/var/spool/mail2line/incoming` | 受信直後の spool | dir `0700`, file `0600` |
| `/var/spool/mail2line/processing` | 処理中の spool | dir `0700`, file `0600` |
| `/var/spool/mail2line/failed` | 処理失敗の spool | dir `0700`, file `0600` |
| `/var/lib/mail2line/dedupe.jsonl` | 重複検知ストア | `0600` |
| `/var/log/mail2line/app.log` | アプリログ | `0600` |

spool / dedupe ディレクトリは存在しなければ自動生成します(`0700`)。
ログディレクトリは親ディレクトリだけ自動生成しますが、設置時に明示的に作成しておくのが推奨です。

```sh
sudo install -d -m 0700 -o root -g root /var/spool/mail2line/incoming
sudo install -d -m 0700 -o root -g root /var/spool/mail2line/processing
sudo install -d -m 0700 -o root -g root /var/spool/mail2line/failed
sudo install -d -m 0700 -o root -g root /var/lib/mail2line
sudo install -d -m 0755 -o root -g root /var/log/mail2line
sudo install -m 0600 config.example.yaml /etc/mail2line/config.yaml
```

---

## 3. Postfix alias 設定

`/etc/aliases` などに次のように記述します。

```aliases
mail2line: "|/usr/local/bin/mail2line"
```

`newaliases` を実行後、Postfix の `alias_maps` で使えるようにしてください。
受信メールは標準入力で渡される前提です。

> 注意: alias 経由で起動されるユーザ(通常は `nobody`)が
> spool / dedupe / log にアクセスできる権限になっていることを確認してください。

---

## 4. 動作モード

シングルバイナリで `-retry` フラグの有無により動作が切り替わります。

### 4.1 受信モード(デフォルト)

```sh
mail2line --config /etc/mail2line/config.yaml
```

- 標準入力から RFC822 メールを読み込みます
- `incoming/` に `.eml` として保存(成功時点で Postfix には exit 0 を返却)
- その後パイプライン(parse → quote 除去 → 整形 → LINE 送信 → dedupe 登録)を同期実行
- spool 保存に失敗した場合のみ exit 75 (`EX_TEMPFAIL`) を返します

### 4.2 手動リトライモード

```sh
# failed/ 配下を全件リトライ(古い順)
mail2line --retry

# 単一ファイルだけリトライ(filename もしくは絶対パス)
mail2line --retry --file 1759999999000000000_abc.eml

# dedupe を無視して強制再送(全送信先に対して)
mail2line --retry --force
```

実行後、標準出力に結果サマリが出力されます。

```
retried=3 succeeded=2 failed=1 skipped=0
```

`failed > 0` の場合は exit code 非 0 となります。

---

## 5. 仕様上のキーポイント

### 5.1 spool 状態遷移
`incoming → processing → 削除(成功) / failed(失敗)`

### 5.2 重複判定
- キーは `Message-ID`
- 欠落時は `SHA256(subject \0 normalized_body \0 from \0 date)` を `sha256:...` で代替
- 必須送信先がすべて成功した時点で dedupe 登録(任意送信先のみ失敗時も dedupe 済みとなる)
- `flock(2)` で排他制御

### 5.3 LINE 送信
- API: `POST /v2/bot/message/push`(設定で上書き可能)
- destination ごとに独立して push
- リトライ対象: `429`, `5xx`, timeout / ネットワークエラー
- 最大 3 回試行、間隔 5s → 15s
- `409` は成功扱い
- `X-Line-Retry-Key` は `dedupe_key + destination_id` を SHA256 → UUIDv4 形式で生成
  (同一メールの同一宛先に対するリトライで一定値となる)

### 5.4 本文長制限
- 上限 3,000 UTF-16 code units
- 対象は `Subject: {subject}\n\n{body}` 全体
- サロゲートペアを破壊しないように切り、末尾に `...(truncated)` を付与
- `...(truncated)` を含めた全体が上限内に収まる

### 5.5 引用除去
本文整形時に以下を順に除去します。
1. `----- Original Message -----` 以降
2. `On ... wrote:` 以降(単一行マッチ)
3. `>` で始まる行

### 5.6 失敗時挙動
- 必須送信先 / 任意送信先のいずれかに最終失敗があれば spool は `failed/` に移動
- 同時に失敗ログメールを 1 通送信(`/usr/sbin/sendmail -t -i` 経由)
- 内容: 受信時刻 / spool path / dedupe key / subject / 失敗送信先一覧 / status / response body / retry count / 本文先頭 500 文字

### 5.7 自動掃除
受信モードの実行ごとに以下を opportunistic に実行します。
- `failed/` 配下で 7 日(設定可)を超えた spool を削除
- dedupe.jsonl の 30 日(設定可)超過エントリを prune

### 5.8 終了コード
| モード | 状態 | exit code |
|---|---|---|
| 受信 | spool 保存成功(送信は非同期評価) | 0 |
| 受信 | spool 保存失敗 / 設定読み込み失敗 | 1 or 75 |
| 手動リトライ | 失敗 0 件 | 0 |
| 手動リトライ | 1 件以上失敗 | 1 |

> 初版では「正常 / 失敗」の二分類です。仕様書 §18.1 で「将来一時失敗・恒久失敗を分けることが望ましい」とされており、`internal/app/app.go` の `Exit*` 定数を細分化することで対応可能です。

---

## 6. 設定 (`config.yaml`)

サンプルは [`config.example.yaml`](config.example.yaml) を参照してください。
不正な YAML / 必須項目欠落の場合は即失敗します(受信モードでは Postfix に失敗返却、手動リトライでは未処理のまま終了)。

主な項目:

| キー | 意味 |
|---|---|
| `paths.*` | spool / dedupe / log のパス |
| `line.channel_access_token` | LINE Messaging API のチャネルアクセストークン |
| `line.destinations[]` | 送信先 (`id`, `required`) |
| `line.api_endpoint` | (任意) push エンドポイント上書き |
| `mail.max_body_utf16_units` | 本文長上限(UTF-16 単位) |
| `mail.subject_fallback` | Subject 空時の代替値 |
| `mail.quote_removal.*` | 引用除去スイッチ |
| `retry.*` | リトライポリシー |
| `failure_mail.*` | 失敗ログメール送信設定 |
| `retention.*` | dedupe / failed の保持期間 |
| `logging.level` | `info` / `warn` / `error` |

---

## 7. ログと logrotate

ログはアプリ自身がローテーションせず、ファイル `paths.log_file` に追記し続けます。
OS 側の `logrotate` で運用してください。

```sh
sudo install -m 0644 logrotate.example /etc/logrotate.d/mail2line
```

(`logrotate.example` は weekly / compress / 26 世代 ≒ 6 ヶ月保持です)

ログは以下を含みます: receive timestamp / spool file path / message-id / fallback dedupe 利用有無 / subject / body length / truncated / destination id / required / LINE status code / retry count / final result。

---

## 8. テスト

```sh
go test ./...
```

主なユニットテスト:
- `internal/format` — UTF-16 truncate(サロゲートペア境界含む)、引用除去、メッセージ組み立て
- `internal/mailparse` — text/plain / multipart / HTML-only / encoded subject
- `internal/dedupe` — Add/Has/Prune と flock 動作

---

## 9. ローカル動作確認

実 Postfix なしでも標準入力にメールを流すだけで動作確認できます。

```sh
cat tests/sample.eml | ./mail2line --config ./test-config.yaml
```

(`test-config.yaml` で `paths.*` を一時ディレクトリに振っておくと安全です)

---

## 10. 設計判断 / 実装メモ

仕様書に明記されていなかった項目について、本実装では以下のように決定しました。

| 項目 | 決定 |
|---|---|
| Go モジュール | `github.com/hitoshiichikawa/mail2line` |
| バイナリ | シングル(`-retry` で切り替え) |
| spool ファイル名 | `{unix_nano}_{rand_hex16}.eml`(衝突回避のため乱数 8 byte) |
| dedupe スキーマ | 1 行 = `{"key":"...","at":"RFC3339"}` |
| dedupe / failed の掃除 | 受信モード実行ごとに opportunistic に実施 |
| 失敗メール送信 | `/usr/sbin/sendmail -t -i` を exec(SMTP 直接接続はしない) |
| 失敗メール `received_at` | spool 保存時刻(Date ヘッダではない) |
| HTML→text | `jaytaylor/html2text` 任せ。失敗時はタグ素朴ストリップにフォールバック |
| `On ... wrote:` 検知 | 単一行マッチ。最大 400 文字までを `wrote:` で終わる行として扱う |
| 重複検知時の incoming 動作 | 即削除(failed には移動しない、ログのみ) |
| 手動 `--force` | 全送信先再送(初版簡略実装。仕様 §14.6 に従い) |
| 終了コード | 受信は 0 / 75、手動リトライは 0 / 1 の二分類 |
| LINE retry key | UUID v4 形式 (`sha256(dedupe_key|dest_id)` の 16 byte をフォーマット) |
| 本文長制限 | `Subject: ... \n\n {body}` の組み立て後の全体に対して適用 |
| ログローテーション | 自前ではなく `logrotate.example` を同梱 |

---

## 11. 実装ファイル一覧

```
main.go                              # CLI エントリ
internal/config/config.go            # YAML ロード / バリデーション / デフォルト
internal/spool/spool.go              # spool dir / file 操作
internal/mailparse/mailparse.go      # MIME パース、本文抽出 (text/plain 優先)
internal/mailparse/decoders.go       # base64 / quoted-printable
internal/format/format.go            # 引用除去・UTF-16 truncate・メッセージ組立
internal/dedupe/dedupe.go            # JSONL + flock dedupe ストア
internal/linesend/linesend.go        # LINE Push API クライアント (retry policy)
internal/failmail/failmail.go        # 失敗通知メール (sendmail -t)
internal/applog/applog.go            # 簡易レベル付きロガー
internal/app/app.go                  # 受信パイプライン
internal/app/retry.go                # 手動リトライコマンド
config.example.yaml                  # 設定サンプル
logrotate.example                    # logrotate サンプル
```
