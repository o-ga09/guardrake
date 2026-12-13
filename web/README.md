# web

guardrake の管理画面(Next.js App Router)。画面の仕様は [docs/spec/screens/](../docs/spec/screens/) にあります。

```sh
pnpm install
pnpm dev        # http://localhost:3000
pnpm test
pnpm lint
pnpm typecheck
pnpm build
```

## API

画面用の API はまだバックエンドにないので、`app/api/` のモックで動きます。データはメモリ上にあり、サーバーを再起動すると元に戻ります。

別の API を使うときは `NEXT_PUBLIC_API_BASE_URL` を指定します(既定は `/api`)。今の受付(`backend/ingest.go`)にあるのは `POST /tasks` だけで、IAM の署名が必要なため、ブラウザから直接は呼べません。

| メソッドとパス | 内容 | バックエンド |
| --- | --- | --- |
| `POST /tasks` | タスクの受付。202 でタスク ID を本文に返す | あり(`title`、`origin`、`run_tests`、`slack_notify` は読まない) |
| `GET /tasks`、`GET /tasks/{id}` | 一覧と詳細 | なし |
| `POST /tasks/{id}/approve`、`retry`、`discard`、`messages` | 承認と操作 | なし |
| `GET /session`、`/dashboard`、`/integrations` | 表示用の情報 | なし |
| `GET`・`PUT /sandbox`、`/security`、`/settings` | 設定 | なし |

応答の形は `lib/api/schemas.ts`(Zod)が定義します。

## 構成

| 場所 | 内容 |
| --- | --- |
| `app/` | ルーティング、`token.css`、モックの API |
| `screens/` | 画面。`components/` を組み合わせる |
| `components/` | 見た目を持つ部品 |
| `lib/api/` | fetch のクライアントと TanStack Query のフック |
| `design/tokens.json` | デザインシステムのトークンの写し(版 `1797085337-b04b`) |

## 規約

- Tailwind のクラスは `components/` にだけ書きます。`app/` と `screens/` では `className` と `style` を使いません。
- 色、余白、文字、角、影は `app/token.css` の値だけを使います。Tailwind の既定値は無効にしています。
- フォームは react-hook-form と Zod を使います。
- API は `lib/api/client.ts` の fetch と `lib/api/hooks.ts` のフックを通します。コード生成はしません。

`pnpm lint` と `tests/design-system.test.ts` がこの規約を確かめます。
