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
| API | `app/api/**/route.mock.ts` のモック(メモリ上) | `backend/api.go`(DynamoDB と S3) |
| サインイン | なし | Cognito(認可コードフローと PKCE) |
| 接続先の指定 | `/api` 固定 | 配信先の `/config.json`(Terraform が置く) |

`next.config.ts` が開発のときだけ `mock.ts` をページの拡張子に足すので、モックは本番のビルドに入りません。

応答の形は `lib/api/schemas.ts`(Zod)が定義します。バックエンドとモックの両方がこの形に合わせます。配置の手順は [infra/README.md](../infra/README.md) にあります。

静的な書き出しのため、タスクの画面は `/tasks/detail?id=task_1` です。

## 構成

| 場所 | 内容 |
| --- | --- |
| `app/` | ルーティング、`token.css`、モックの API |
| `screens/` | 画面。`components/` を組み合わせる |
| `components/` | 見た目を持つ部品 |
| `lib/api/` | fetch のクライアントと TanStack Query のフック |
| `lib/auth.ts`、`lib/config.ts` | サインインと接続先 |
| `design/tokens.json` | デザインシステムのトークンの写し(版 `1797085337-b04b`) |

## 規約

- Tailwind のクラスは `components/` にだけ書きます。`app/` と `screens/` では `className` と `style` を使いません。
- 色、余白、文字、角、影は `app/token.css` の値だけを使います。Tailwind の既定値は無効にしています。
- フォームは react-hook-form と Zod を使います。
- API は `lib/api/client.ts` の fetch と `lib/api/hooks.ts` のフックを通します。コード生成はしません。

`pnpm lint` と `tests/design-system.test.ts` がこの規約を確かめます。
