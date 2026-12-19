// 開発で使う API の代わり(MSW)。本物は backend/api.go。
// 状態はブラウザのメモリ上にあり、ページを読み込み直すと元に戻る。
import { http, HttpResponse } from "msw";
import { z } from "zod";
import { createTaskSchema, decideEgressRequestSchema, messageSchema } from "../api/requests";
import { preferencesSchema, sandboxSettingsSchema, securitySettingsSchema } from "../api/schemas";
import { at, image, memoryLimitMiB, model, repositories, seedArtifacts, seedAutofix, seedTriggers } from "./data";
import { createStore, MockError, type Store } from "./store";

const region = "ap-northeast-1(東京)";
const item = (label: string, value: string) => ({ label, value });

async function respond(body: () => unknown | Promise<unknown>): Promise<Response> {
  try {
    const result = await body();
    if (result instanceof Response) return result;
    return result === undefined ? new HttpResponse(null, { status: 204 }) : HttpResponse.json(result as object);
  } catch (error) {
    if (error instanceof MockError) return new HttpResponse(error.message, { status: error.status });
    if (error instanceof z.ZodError || error instanceof SyntaxError) {
      return new HttpResponse("リクエストの形式が正しくありません", { status: 400 });
    }
    throw error;
  }
}

export function createHandlers(store: Store = createStore()) {
  const triggers = seedTriggers();
  const running = () => store.all().filter((t) => t.status === "running" || t.status === "testing");

  return [
    http.get("*/api/session", () =>
      respond(() => ({
        user: { name: "Dev Admin", initials: "DA" },
        region,
        sandboxImage: `goccy/${image}`,
        model,
        slackChannel: "#dev-alerts",
        runningSandboxes: running().length,
        repositories,
      })),
    ),
    http.get("*/api/dashboard", () =>
      respond(() => {
        const tasks = store.all();
        const active = tasks.find((t) => ["awaiting_approval", "running", "testing", "queued"].includes(t.status));
        return {
          ...store.stats(),
          activeTaskId: active?.id ?? null,
          awaiting: tasks.filter((t) => t.status === "awaiting_approval").map((t) => ({ id: t.id, repo: t.repo })),
          llmCostUsd: 0.64,
        };
      }),
    ),
    http.get("*/api/tasks", ({ request }) =>
      respond(() => {
        const params = new URL(request.url).searchParams;
        return store.list({
          status: params.get("status"),
          q: params.get("q"),
          repo: params.get("repo"),
          page: Number(params.get("page")),
        });
      }),
    ),
    // 本物と同じく、202 でタスク ID を本文に返す。
    http.post("*/api/tasks", ({ request }) =>
      respond(async () => new HttpResponse(store.create(createTaskSchema.parse(await request.json())), { status: 202 })),
    ),
    http.get<{ id: string }>("*/api/tasks/:id", ({ params }) => respond(() => store.find(params.id))),
    http.post<{ id: string; action: string }>("*/api/tasks/:id/:action", ({ params, request }) =>
      respond(async () => {
        const { id, action } = params;
        switch (action) {
          case "approve":
            return store.approve(id);
          case "retry":
            return store.retry(id);
          case "discard":
            return store.discard(id);
          case "messages":
            return store.message(id, messageSchema.parse(await request.json()));
          default:
            throw new MockError(404, "not found");
        }
      }),
    ),
    http.get("*/api/triggers", () => respond(() => triggers)),
    http.put<{ id: string }>("*/api/triggers/:id", ({ params, request }) =>
      respond(async () => {
        const trigger = triggers.find((t) => t.id === params.id);
        if (!trigger) throw new MockError(404, "not found");
        trigger.enabled = z.object({ enabled: z.boolean() }).parse(await request.json()).enabled;
      }),
    ),
    http.get("*/api/artifacts", () => respond(() => seedArtifacts())),
    http.get("*/api/autofix", () => respond(() => seedAutofix())),
    http.get("*/api/sandbox", () =>
      respond(() => ({
        settings: store.settings.sandbox,
        platform: "AWS Lambda(ARM64、provided.al2023)",
        region,
        memoryLimitMiB,
        running: running().map((t) => ({
          id: t.sandbox.id,
          taskId: t.id,
          memoryMiB: t.sandbox.memoryMiB ?? 0,
          durationSeconds: Math.max(0, Math.round((Date.now() - Date.parse(t.requestedAt)) / 1000)),
          status: t.status,
        })),
      })),
    ),
    http.put("*/api/sandbox", ({ request }) =>
      respond(async () => {
        store.settings.sandbox = sandboxSettingsSchema.parse(await request.json());
      }),
    ),
    http.get("*/api/security", () => respond(() => ({ settings: store.settings.security, audit: store.audit }))),
    http.put("*/api/security", ({ request }) =>
      respond(async () => {
        store.settings.security = securitySettingsSchema.parse(await request.json());
      }),
    ),
    http.get("*/api/egress-requests", () => respond(() => store.egressRequests)),
    http.post<{ host: string }>("*/api/egress-requests/:host", ({ params, request }) =>
      respond(async () => {
        store.decideEgressRequest(decodeURIComponent(params.host), decideEgressRequestSchema.parse(await request.json()));
      }),
    ),
    http.get("*/api/settings", () =>
      respond(() => ({
        preferences: store.settings.preferences,
        region,
        members: [
          { name: "Dev Admin", role: "admin", lastActiveAt: at(0, "09:41:00") },
          { name: "Reviewer", role: "approver", lastActiveAt: at(1, "17:06:00") },
          { name: "Guest", role: "viewer", lastActiveAt: at(4, "10:00:00") },
        ],
      })),
    ),
    http.put("*/api/settings", ({ request }) =>
      respond(async () => {
        store.settings.preferences = preferencesSchema.parse(await request.json());
      }),
    ),
    // ログインは 2 秒で認可ページの URL が出て、どのコードでも成功する。
    http.get("*/api/claude", () => respond(() => store.claude())),
    http.post("*/api/claude/login", () => respond(() => store.startClaudeLogin())),
    http.post("*/api/claude/code", () => respond(() => store.sendClaudeCode())),
    http.post("*/api/claude/logout", () => respond(() => store.logoutClaude())),
    http.get("*/api/integrations", () =>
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
          items: [item("基盤", "AWS Lambda(ARM64)"), item("ランタイム", "provided.al2023"), item("稼働中の VM", String(running().length))],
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
      ]),
    ),
  ];
}
