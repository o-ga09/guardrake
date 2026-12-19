import { z } from "zod";
import { accessToken } from "../auth";
import { loadConfig } from "../config";
import type { CreateTaskRequest, DecideEgressRequest, MessageRequest } from "./requests";
import {
  artifactsSchema,
  autofixListSchema,
  claudeAccountSchema,
  dashboardSchema,
  egressRequestsSchema,
  integrationsSchema,
  sandboxSchema,
  securitySchema,
  sessionSchema,
  settingsSchema,
  taskListSchema,
  taskSchema,
  triggersSchema,
  type Preferences,
  type SandboxSettings,
  type SecuritySettings,
  type TaskStatus,
} from "./schemas";

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

async function send(path: string, method = "GET", body?: unknown): Promise<Response> {
  const { apiBaseUrl } = await loadConfig();
  const token = await accessToken();
  const headers: Record<string, string> = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (token) headers.Authorization = `Bearer ${token}`;
  const res = await fetch(apiBaseUrl + path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) throw new ApiError(res.status, (await res.text()) || res.statusText);
  return res;
}

async function get<T>(schema: z.ZodType<T>, path: string): Promise<T> {
  return schema.parse(await (await send(path)).json());
}

export type TaskFilter = { status?: TaskStatus; q?: string; repo?: string; page?: number };

function query(filter: TaskFilter): string {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(filter)) {
    if (value !== undefined && value !== "") params.set(key, String(value));
  }
  return params.size === 0 ? "" : `?${params}`;
}

const id = encodeURIComponent;

export const api = {
  session: () => get(sessionSchema, "/session"),
  dashboard: () => get(dashboardSchema, "/dashboard"),
  tasks: (filter: TaskFilter) => get(taskListSchema, `/tasks${query(filter)}`),
  task: (taskId: string) => get(taskSchema, `/tasks/${id(taskId)}`),
  // 受付は JSON ではなく、タスク ID だけを本文で返す。
  createTask: async (request: CreateTaskRequest) => (await send("/tasks", "POST", request)).text(),
  // 承認するのは、画面に出した差分。別の差分に変わっていたら API が断る。
  approveTask: async ({ taskId, patchSha256 }: { taskId: string; patchSha256: string }) =>
    void (await send(`/tasks/${id(taskId)}/approve`, "POST", { patch_sha256: patchSha256 })),
  retryTask: async (taskId: string) => void (await send(`/tasks/${id(taskId)}/retry`, "POST")),
  discardTask: async (taskId: string) => void (await send(`/tasks/${id(taskId)}/discard`, "POST")),
  sendMessage: async (taskId: string, message: MessageRequest) =>
    void (await send(`/tasks/${id(taskId)}/messages`, "POST", message)),
  sandbox: () => get(sandboxSchema, "/sandbox"),
  saveSandbox: async (settings: SandboxSettings) => void (await send("/sandbox", "PUT", settings)),
  claude: () => get(claudeAccountSchema, "/claude"),
  startClaudeLogin: async () => void (await send("/claude/login", "POST")),
  sendClaudeCode: async (code: string) => void (await send("/claude/code", "POST", { code })),
  logoutClaude: async () => void (await send("/claude/logout", "POST")),
  integrations: () => get(integrationsSchema, "/integrations"),
  security: () => get(securitySchema, "/security"),
  saveSecurity: async (settings: SecuritySettings) => void (await send("/security", "PUT", settings)),
  egressRequests: () => get(egressRequestsSchema, "/egress-requests"),
  decideEgressRequest: async ({ host, ...body }: { host: string } & DecideEgressRequest) =>
    void (await send(`/egress-requests/${id(host)}`, "POST", body)),
  triggers: () => get(triggersSchema, "/triggers"),
  setTrigger: async ({ triggerId, enabled }: { triggerId: string; enabled: boolean }) =>
    void (await send(`/triggers/${id(triggerId)}`, "PUT", { enabled })),
  artifacts: () => get(artifactsSchema, "/artifacts"),
  autofix: () => get(autofixListSchema, "/autofix"),
  settings: () => get(settingsSchema, "/settings"),
  saveSettings: async (preferences: Preferences) => void (await send("/settings", "PUT", preferences)),
};
