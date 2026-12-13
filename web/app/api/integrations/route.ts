import { model } from "@/lib/mock/data";
import { respond } from "@/lib/mock/respond";
import { store } from "@/lib/mock/store";

const item = (label: string, value: string) => ({ label, value });

export const GET = () =>
  respond(() => [
    {
      id: "github",
      name: "GitHub App",
      state: "connected",
      items: [
        item("アカウント", "my-org"),
        item("対象リポジトリ", "2 件"),
        item("権限", "コードの読み書き、PR の作成"),
        item("ブランチの接頭辞", "agent/"),
      ],
    },
    {
      id: "slack",
      name: "Slack 連携",
      state: "connected",
      items: [item("チャンネル", "#dev-alerts"), item("スレッド返信", "有効"), item("通知する状態", "承認待ち、失敗")],
    },
    {
      id: "vertex",
      name: "Vertex AI",
      state: "connected",
      items: [item("モデル", model), item("ロケーション", "global"), item("本日のコスト", "$0.64")],
    },
    {
      id: "aws",
      name: "AWS ホスト",
      state: "running",
      items: [item("基盤", "AWS Lambda(ARM64)"), item("ランタイム", "provided.al2023"), item("稼働中の VM", String(store().all().filter((t) => t.status === "running" || t.status === "testing").length))],
    },
    {
      id: "webhook",
      name: "GitHub Webhook",
      state: "enabled",
      items: [item("イベント", "Issue のラベル付与"), item("起点", "guardrake ラベル"), item("署名の検証", "有効")],
    },
    {
      id: "gitlab",
      name: "GitLab",
      state: "disconnected",
      items: [item("用途", "GitLab のリポジトリを対象にする"), item("必要な権限", "API の読み書き")],
    },
  ]);
