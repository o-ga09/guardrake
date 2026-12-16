import { z } from "zod";

// 接続先は環境ごとに違うので、ビルドに焼き込まず、配信時の config.json から読む。
// config.json は Terraform が置く(infra/app/web.tf)。開発サーバーではモックを使う。

const configSchema = z.object({
  apiBaseUrl: z.string(),
  authority: z.string(),
  clientId: z.string(),
  cognitoDomain: z.string(),
  /** ログイン画面のボタンで直接開く外部の IdP(例: "Google")。無ければ Cognito の画面を開く。 */
  identityProvider: z.string().optional(),
});
export type Config = z.infer<typeof configSchema>;

export const authEnabled = process.env.NODE_ENV === "production";

let loading: Promise<Config> | undefined;

export function loadConfig(): Promise<Config> {
  if (!authEnabled) return Promise.resolve({ apiBaseUrl: "/api", authority: "", clientId: "", cognitoDomain: "" });
  return (loading ??= fetch("/config.json", { cache: "no-store" })
    .then(async (res) => configSchema.parse(await res.json()))
    .catch((error) => {
      loading = undefined;
      throw error;
    }));
}
