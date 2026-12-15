# coffee-log

コーヒーの抽出を記録する個人用サービス。Cloudflare Workers 上で Go（[syumai/workers-go](https://github.com/syumai/workers-go)）を動かし、画面はサーバー側で HTML を返す。

要件定義: https://claude.ai/artifact/BB5NCWHR6owqxeJgzyzHzp

## ログイン（Cloudflare Access）

アプリにログイン画面はなく、Cloudflare Access でアプリ全体を本人のメールアドレスだけに制限する。
Access を経由しない経路から直接アクセスされても使えないよう、アプリ側でも Access が付ける JWT（`Cf-Access-Jwt-Assertion` ヘッダー）を検証し、署名・iss・aud・有効期限・メールアドレスが一致しないリクエストは 403 を返す。

### 設定

| 変数 | 内容 |
| --- | --- |
| `ACCESS_TEAM_DOMAIN` | Access のチームドメイン（例: `myteam.cloudflareaccess.com`） |
| `ACCESS_AUD` | Access アプリケーションの AUD タグ |
| `ALLOWED_EMAIL` | 利用を許可する本人のメールアドレス |
| `DEV_EMAIL` | 開発時のみ。設定すると検証を省き、localhost からのアクセスをこのメールで扱う |

本番の値は公開リポジトリに置かず、`wrangler secret put` で設定する。

```console
npx wrangler secret put ACCESS_TEAM_DOMAIN
npx wrangler secret put ACCESS_AUD
npx wrangler secret put ALLOWED_EMAIL
```

### Cloudflare Access の準備

1. Zero Trust ダッシュボードで Access アプリケーション（Self-hosted）を作り、このワーカーのドメインを対象にする。workers.dev を使う場合はワーカーの Settings > Domains & Routes から workers.dev の Access を有効にしてもよい。
2. ポリシーは Include: Emails に本人のメールアドレスだけを指定する。
3. アプリケーションの AUD タグを `ACCESS_AUD` に設定する。

## 開発

```console
npm install
cp .dev.vars.example .dev.vars
npm start        # wrangler dev（http://localhost:8787）
go test ./...
```

`go run .` でも Workers なしで起動できる（`DEV_EMAIL=dev@example.com go run .`）。D1 など Cloudflare の機能は使えない。

## デプロイ

```console
npm run deploy
```

Go の Wasm は約 15 MB（gzip で約 3.6 MB）。2026-09 から Workers のサイズ上限は全プランで非圧縮 64 MiB になり、無料プランでもデプロイできる。
