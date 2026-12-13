import { z } from "zod";
import type { CreateTaskRequest, MessageRequest } from "./requests";
import {
  dashboardSchema,
  integrationsSchema,
  sandboxSchema,
  securitySchema,
  sessionSchema,
  settingsSchema,
  taskListSchema,
  taskSchema,
  type Preferences,
  type SandboxSettings,
  type SecuritySettings,
  type TaskStatus,
} from "./schemas";

const baseUrl = process.env.NEXT_PUBLIC_API_BASE_URL ?? "/api";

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
  const res = await fetch(baseUrl + path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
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
  approveTask: async (taskId: string) => void (await send(`/tasks/${id(taskId)}/approve`, "POST")),
  retryTask: async (taskId: string) => void (await send(`/tasks/${id(taskId)}/retry`, "POST")),
  discardTask: async (taskId: string) => void (await send(`/tasks/${id(taskId)}/discard`, "POST")),
  sendMessage: async (taskId: string, message: MessageRequest) =>
    void (await send(`/tasks/${id(taskId)}/messages`, "POST", message)),
  sandbox: () => get(sandboxSchema, "/sandbox"),
  saveSandbox: async (settings: SandboxSettings) => void (await send("/sandbox", "PUT", settings)),
  integrations: () => get(integrationsSchema, "/integrations"),
  security: () => get(securitySchema, "/security"),
  saveSecurity: async (settings: SecuritySettings) => void (await send("/security", "PUT", settings)),
  settings: () => get(settingsSchema, "/settings"),
  saveSettings: async (preferences: Preferences) => void (await send("/settings", "PUT", preferences)),
};
