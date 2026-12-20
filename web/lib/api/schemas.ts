import { z } from "zod";

// API の応答の形。型もここから作る。

export const taskStatusSchema = z.enum([
  "queued",
  "running",
  "testing",
  "awaiting_approval",
  "approved",
  "completed",
  "failed",
  "discarded",
  "expired",
]);
export type TaskStatus = z.infer<typeof taskStatusSchema>;

export const permissionSchema = z.enum(["ask", "auto_edit", "plan", "bypass"]);
export type Permission = z.infer<typeof permissionSchema>;

export const sessionSchema = z.object({
  user: z.object({ name: z.string(), initials: z.string() }),
  region: z.string(),
  sandboxImage: z.string(),
  model: z.string(),
  slackChannel: z.string(),
  runningSandboxes: z.number(),
  // branches は候補。バックエンドがまだ返さないので、無ければ空。
  repositories: z.array(z.object({ name: z.string(), branches: z.array(z.string()).default([]) })),
});
export type Session = z.infer<typeof sessionSchema>;

const logLineSchema = z.object({
  time: z.string(),
  tag: z.enum(["HOST", "LLM", "SANDBOX", "SYSTEM"]),
  text: z.string(),
});
export type LogLine = z.infer<typeof logLineSchema>;

export const progressStepSchema = z.object({
  label: z.string(),
  state: z.enum(["done", "active", "pending", "failed"]),
});
export type ProgressStep = z.infer<typeof progressStepSchema>;

const diffSchema = z.object({ file: z.string(), lines: z.array(z.string()) });

export const taskSummarySchema = z.object({
  id: z.string(),
  title: z.string(),
  note: z.string(),
  repo: z.string(),
  branch: z.string(),
  status: taskStatusSchema,
  agent: z.string(),
  durationSeconds: z.number().nullable(),
  updatedAt: z.string(),
});
export type TaskSummary = z.infer<typeof taskSummarySchema>;

export const taskSchema = taskSummarySchema.extend({
  prompt: z.string(),
  origin: z.string().nullable(),
  requestedAt: z.string(),
  workBranch: z.string().nullable(),
  slackNotify: z.boolean(),
  steps: z.array(progressStepSchema),
  logs: z.array(logLineSchema),
  changes: z.array(z.string()),
  diffs: z.array(diffSchema),
  files: z.array(z.object({ path: z.string(), added: z.number(), removed: z.number() })),
  tests: z.array(z.object({ name: z.string(), result: z.enum(["passed", "failed", "running"]) })),
  failure: z.object({ tests: z.array(z.string()), cause: z.string() }).nullable(),
  approval: z.object({ by: z.string(), at: z.string() }).nullable(),
  pullRequest: z.object({ number: z.number(), url: z.string(), title: z.string() }).nullable(),
  messages: z.array(z.object({ text: z.string(), at: z.string() })),
  /** 差分を出せない、PR を作れなかった、などの知らせ。 */
  notice: z.string().nullable(),
  /** 表示中の差分の名前。null なら承認できない。 */
  patchSha256: z.string().nullable(),
  /** タスク実行中に Egress Gateway が遮断した接続先ホスト。 */
  blockedHosts: z.array(z.string()).default([]),
  sandbox: z.object({
    id: z.string(),
    cpuPercent: z.number().nullable(),
    memoryMiB: z.number().nullable(),
    memoryLimitMiB: z.number(),
  }),
});
export type Task = z.infer<typeof taskSchema>;

export const taskListSchema = z.object({
  items: z.array(taskSummarySchema),
  total: z.number(),
  page: z.number(),
  perPage: z.number(),
  stats: z.object({
    awaiting: z.number(),
    successRate: z.number().nullable(),
    averageSeconds: z.number().nullable(),
  }),
});
export type TaskList = z.infer<typeof taskListSchema>;

export const dashboardSchema = z.object({
  activeTaskId: z.string().nullable(),
  awaiting: z.array(z.object({ id: z.string(), repo: z.string() })),
  successRate: z.number().nullable(),
  runs: z.number(),
  failures: z.number(),
  averageSeconds: z.number().nullable(),
  llmCostUsd: z.number().nullable(),
});
export type Dashboard = z.infer<typeof dashboardSchema>;

export const sandboxSettingsSchema = z.object({
  image: z.string(),
  timeoutMinutes: z.union([z.literal(5), z.literal(10), z.literal(30)]),
  concurrency: z.union([z.literal(1), z.literal(3)]),
  readOnlyRootfs: z.boolean(),
  unprivileged: z.boolean(),
  retentionHours: z.union([z.literal(1), z.literal(24), z.literal(72)]),
});
export type SandboxSettings = z.infer<typeof sandboxSettingsSchema>;

export const sandboxSchema = z.object({
  settings: sandboxSettingsSchema,
  platform: z.string(),
  region: z.string(),
  memoryLimitMiB: z.number(),
  running: z.array(
    z.object({
      id: z.string(),
      taskId: z.string(),
      memoryMiB: z.number(),
      durationSeconds: z.number(),
      status: taskStatusSchema,
    }),
  ),
});
export type Sandbox = z.infer<typeof sandboxSchema>;

export const integrationsSchema = z.array(
  z.object({
    id: z.string(),
    name: z.string(),
    state: z.enum(["connected", "running", "enabled", "disconnected"]),
    items: z.array(z.object({ label: z.string(), value: z.string() })),
  }),
);
export type Integrations = z.infer<typeof integrationsSchema>;

/** Claude のログイン。backend/login.go の loginState。トークンは含まない。 */
export const claudeAccountSchema = z.object({
  status: z.enum(["logged_out", "starting", "waiting_code", "verifying", "done", "failed"]),
  url: z.string(),
  error: z.string(),
  loggedIn: z.boolean(),
  loggedInAt: z.string(),
});
export type ClaudeAccount = z.infer<typeof claudeAccountSchema>;

export const securitySettingsSchema = z.object({
  maskLogs: z.boolean(),
  restrictPaths: z.boolean(),
  protectBranches: z.boolean(),
  allowedPaths: z.array(z.string()),
  deniedPaths: z.array(z.string()),
  webSearch: z.boolean(),
  fetchDomains: z.array(z.string()),
  repoFetchDomains: z.record(z.string(), z.array(z.string())).default({}),
});
export type SecuritySettings = z.infer<typeof securitySettingsSchema>;

export const egressScopeSchema = z.enum(["task", "repo", "global"]);
export type EgressScope = z.infer<typeof egressScopeSchema>;

export const egressRequestStatusSchema = z.enum(["pending", "approved", "denied"]);
export type EgressRequestStatus = z.infer<typeof egressRequestStatusSchema>;

export const egressRequestSchema = z.object({
  host: z.string(),
  status: egressRequestStatusSchema,
  firstTaskId: z.string(),
  firstRepo: z.string(),
  lastTaskId: z.string(),
  lastRepo: z.string(),
  count: z.number().int(),
  firstSeenAt: z.string(),
  lastSeenAt: z.string(),
  scope: z.union([egressScopeSchema, z.literal("")]),
  scopeTarget: z.string(),
  decidedBy: z.string(),
  decidedAt: z.string().nullable(),
  riskWarning: z.string(),
});
export type EgressRequest = z.infer<typeof egressRequestSchema>;
export const egressRequestsSchema = z.array(egressRequestSchema);

export const securitySchema = z.object({
  settings: securitySettingsSchema,
  audit: z.array(
    z.object({
      id: z.string(),
      at: z.string(),
      action: z.string(),
      target: z.string(),
      actor: z.string(),
      result: z.enum(["done", "blocked", "failed"]),
    }),
  ),
});
export type Security = z.infer<typeof securitySchema>;

export const preferencesSchema = z.object({
  language: z.enum(["ja", "en"]),
  timezone: z.enum(["Asia/Tokyo", "UTC"]),
  theme: z.enum(["dark", "light"]),
  notifyAwaiting: z.boolean(),
  notifyFailed: z.boolean(),
  notifyCompleted: z.boolean(),
  logRetentionDays: z.union([z.literal(7), z.literal(30), z.literal(90)]),
});
export type Preferences = z.infer<typeof preferencesSchema>;

export const settingsSchema = z.object({
  preferences: preferencesSchema,
  region: z.string(),
  members: z.array(
    z.object({ name: z.string(), role: z.enum(["admin", "approver", "viewer"]), lastActiveAt: z.string() }),
  ),
});
export type Settings = z.infer<typeof settingsSchema>;

export const triggerSchema = z.object({
  id: z.string(),
  name: z.string(),
  icon: z.enum(["chat", "bell", "branch", "calendar", "alert", "link"]),
  /** 起動のきっかけ。 */
  condition: z.string(),
  /** 起動するタスクの種類。 */
  kinds: z.array(z.enum(["coding", "research"])),
  /** 最終起動。未使用なら null。 */
  lastRunAt: z.string().nullable(),
  enabled: z.boolean(),
});
export type Trigger = z.infer<typeof triggerSchema>;
export const triggersSchema = z.array(triggerSchema);

export const artifactSchema = z.object({
  id: z.string(),
  kind: z.enum(["report", "evidence", "diagram", "log"]),
  title: z.string(),
  version: z.number().int().positive(),
  source: z.string(),
  updatedAt: z.string(),
});
export type Artifact = z.infer<typeof artifactSchema>;
export const artifactsSchema = z.array(artifactSchema);

export const autofixSchema = z.object({
  id: z.string(),
  number: z.number().int(),
  title: z.string(),
  branch: z.string(),
  reason: z.string(),
  status: z.enum(["awaiting_approval", "fixing", "limit_reached", "applied", "discarded"]),
  attempt: z.number().int(),
  maxAttempts: z.number().int(),
  updatedAt: z.string(),
});
export type Autofix = z.infer<typeof autofixSchema>;
export const autofixListSchema = z.array(autofixSchema);
