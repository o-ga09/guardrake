# web

guardrake の管理画面(Next.js App Router)。画面の仕様は [docs/spec/screens/](../docs/spec/screens/) にあります。

```sh
pnpm install
pnpm dev        # http://localhost:3000(モックの API、サインインなし)
pnpm test
pnpm lint
pnpm typecheck
pnpm build      # out/ に静的ファイルを書き出す
```

## 開発と本番の違い

| | 開発(`pnpm dev`) | 本番(`pnpm build`) |
| --- | --- | --- |
| API | MSW のモック(`lib/mock/`。ブラウザのメモリ上で、読み込み直すと元に戻る) | `backend/api.go`(DynamoDB と S3) |
| サインイン | なし | Cognito(認可コードフローと PKCE) |
| 接続先の指定 | `/api` 固定 | 配信先の `/config.json`(Terraform が置く) |

モックは開発のときだけ読み込むので、本番のビルドには入りません。`public/mockServiceWorker.js` は MSW が生成するファイルで、ビルドのあとに `out/` から消します。MSW を更新したら `pnpm exec msw init public/` で作り直します。

応答の形は `lib/api/schemas.ts`(Zod)が定義します。バックエンドとモックの両方がこの形に合わせます。配置の手順は [infra/README.md](../infra/README.md) にあります。

静的な書き出しのため、チャットの画面は `/chat/detail?id=task_1` です。新しいチャットは `/chat` です。

## ログイン画面

本番で未サインインのときは、ログイン画面(`/login` と同じ)を出し、ボタンでサインインを始めます。`config.json` に `identityProvider`(例: `"Google"`)があれば、ボタンから Cognito の画面を経ずにその IdP へ移ります。無ければ、これまでどおり Cognito の画面を開きます。

## 構成

| 場所 | 内容 |
| --- | --- |
| `app/` | ルーティング、`token.css` |
| `screens/` | 画面。`components/` を組み合わせる |
| `components/` | 見た目を持つ部品 |
| `lib/api/` | fetch のクライアントと TanStack Query のフック |
| `lib/auth.ts`、`lib/config.ts` | サインインと接続先 |
| `lib/mock/` | 開発で使う API のモック(MSW) |
| `design/tokens.json` | デザインシステムのトークンの写し(版 `1797085337-b04b`) |

## 規約

- Tailwind のクラスは `components/` にだけ書きます。`app/` と `screens/` では `className` と `style` を使いません。
- 色、余白、文字、角、影は `app/token.css` の値だけを使います。Tailwind の既定値は無効にしています。
- フォームは react-hook-form と Zod を使います。
- API は `lib/api/client.ts` の fetch と `lib/api/hooks.ts` のフックを通します。コード生成はしません。

`pnpm lint` と `tests/design-system.test.ts` がこの規約を確かめます。
