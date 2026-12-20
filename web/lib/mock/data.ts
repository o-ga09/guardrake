// 画面デザインのサンプル値をもとにしたモックのデータ。
// モデル、版、メモリは docs/spec/02-architecture.md の値にしている。
import type { Artifact, Autofix, EgressRequest, Preferences, ProgressStep, SandboxSettings, SecuritySettings, Task, TaskStatus, Trigger } from "../api/schemas";

export const model = "Vertex AI Gemini Neon";
export const image = "go-linux v0.1.1";
export const memoryLimitMiB = 4095;

export const repositories = [
  { name: "my-org/user-service", branches: ["main", "develop", "release/1.4"] },
  { name: "my-org/auth-api", branches: ["main", "develop"] },
];

/** 今日から daysAgo 日前の、日本時間の時刻。 */
export function at(daysAgo: number, time: string): string {
  const day = new Date(Date.now() + 9 * 3600_000 - daysAgo * 86_400_000).toISOString().slice(0, 10);
  return new Date(`${day}T${time}+09:00`).toISOString();
}

export function blankTask(
  id: string,
  title: string,
  status: TaskStatus,
  updatedAt: string,
  rest: Partial<Task> = {},
): Task {
  return {
    id,
    title,
    status,
    updatedAt,
    note: "",
    repo: "my-org/user-service",
    branch: "main",
    agent: model,
    durationSeconds: null,
    prompt: title,
    origin: null,
    requestedAt: updatedAt,
    workBranch: null,
    slackNotify: true,
    steps: progressSteps(status),
    logs: [],
    changes: [],
    diffs: [],
    files: [],
    tests: [],
    failure: null,
    approval: null,
    pullRequest: null,
    messages: [],
    notice: null,
    patchSha256: `mock-${id}`,
    blockedHosts: [],
    sandbox: { id: `vm-${id.replace(/\D/g, "").padStart(3, "0")}`, cpuPercent: null, memoryMiB: null, memoryLimitMiB },
    ...rest,
  };
}

function done(n: number, title: string, repo: string, updatedAt: string, pr: number, seconds: number): Task {
  const url = `https://github.com/${repo}/pull/${pr}`;
  return blankTask(`task_${n}`, title, "completed", updatedAt, {
    repo,
    note: `PR #${pr}`,
    durationSeconds: seconds,
    pullRequest: { number: pr, url, title },
    approval: { by: "Dev Admin", at: updatedAt },
  });
}

const paginationDiff = [
  "@@ -42,6 +42,12 @@ func GetUsers(w http.ResponseWriter, r *http.Request) {",
  "-    offset := page * limit",
  "+    if page < 1 { page = 1 }",
  "+    if limit < 1 || limit > 100 { limit = 20 }",
  "+    offset := (page - 1) * limit",
];

export function seedTasks(): Task[] {
  return [
    blankTask("task_142", "ユーザー一覧 API のページネーションを修正", "awaiting_approval", at(0, "09:43:00"), {
      note: "承認を待っています",
      prompt:
        "ユーザー一覧 API(/api/v1/users)のページネーションにバグがあります。page=0 だと空のデータが返るかエラーになります。\n\nテストを書いて、offset = (page - 1) * limit になるように修正してください。\nlimit が 0 以下や 100 超の時のガードレール(デフォルト 20)も入れてほしいです。",
      origin: "GitHub Issue #84(Webhook)",
      requestedAt: at(0, "09:40:00"),
      durationSeconds: 82,
      workBranch: "agent/fix-pagination",
      logs: [
        { time: "09:42:10", tag: "HOST", text: "ワークスペースをマウント(my-org/user-service)" },
        { time: "09:42:12", tag: "LLM", text: "handlers/users.go:42 で offset の計算ミスを検出" },
        { time: "09:42:14", tag: "SANDBOX", text: "ページネーション修正とガードレールを適用" },
        { time: "09:42:15", tag: "SANDBOX", text: "go test -v ./handlers/... -run TestUserPagination" },
        { time: "09:42:17", tag: "SANDBOX", text: "PASS: TestUserPagination (0.14s) — 4 ケース成功" },
        { time: "09:42:19", tag: "HOST", text: "差分を生成。サンドボックスを破棄し、承認を待機中" },
      ],
      changes: [
        "page < 1 の場合に 1 に補正",
        "limit が 1 未満または 100 超の場合にデフォルト 20 に制限",
        "offset 計算を (page - 1) * limit に修正",
        "handlers/users_test.go に正常系・境界系のテストケースを追加",
      ],
      diffs: [{ file: "handlers/users.go", lines: paginationDiff }],
      files: [
        { path: "handlers/users.go", added: 6, removed: 1 },
        { path: "handlers/users_test.go", added: 32, removed: 0 },
      ],
      tests: [{ name: "TestUserPagination", result: "passed" }],
      sandbox: { id: "vm-042", cpuPercent: 0, memoryMiB: 1229, memoryLimitMiB },
    }),
    done(141, "ヘルスチェックのエンドポイントを追加", "my-org/user-service", at(1, "17:05:00"), 320, 78),
    done(140, "認証バリデーションを更新", "my-org/auth-api", at(1, "14:21:00"), 319, 123),
    blankTask("task_139", "Dockerfile の entrypoint を修正", "failed", at(1, "11:09:00"), {
      note: "テスト失敗",
      prompt: "Dockerfile の entrypoint が壊れていて、コンテナが起動しません。修正してください。",
      requestedAt: at(1, "11:08:00"),
      durationSeconds: 48,
      logs: [
        { time: "11:08:20", tag: "HOST", text: "ワークスペースをマウント(my-org/user-service)" },
        { time: "11:08:41", tag: "SANDBOX", text: "go test ./..." },
        { time: "11:09:02", tag: "SANDBOX", text: "FAIL: TestEntrypoint (0.02s)" },
        { time: "11:09:03", tag: "SYSTEM", text: "テスト失敗でタスクを停止" },
      ],
      tests: [
        { name: "TestHealthcheck", result: "passed" },
        { name: "TestEntrypoint", result: "failed" },
      ],
      failure: { tests: ["TestEntrypoint"], cause: "entrypoint が参照する実行ファイルがイメージに含まれていない可能性があります。" },
      blockedHosts: ["gist.github.com"],
      sandbox: { id: "vm-039", cpuPercent: 0, memoryMiB: 614, memoryLimitMiB },
    }),
    done(138, "DB マイグレーションの整理", "my-org/user-service", at(3, "16:40:00"), 317, 112),
    done(137, "ログ出力のフォーマットを統一", "my-org/auth-api", at(3, "10:12:00"), 316, 65),
    done(136, "依存パッケージの更新", "my-org/user-service", at(4, "15:30:00"), 315, 160),
    blankTask("task_135", "CI のキャッシュ設定を修正", "failed", at(4, "09:55:00"), {
      repo: "my-org/auth-api",
      note: "テスト失敗",
      durationSeconds: 31,
      failure: { tests: [], cause: "テストの実行に失敗しました。" },
    }),
    done(134, "README の手順を更新", "my-org/user-service", at(5, "18:02:00"), 312, 54),
    done(133, "エラーレスポンスの形式を統一", "my-org/auth-api", at(6, "13:47:00"), 310, 141),
  ];
}

export const defaultSandbox: SandboxSettings = {
  image,
  timeoutMinutes: 10,
  concurrency: 3,
  readOnlyRootfs: true,
  unprivileged: true,
  retentionHours: 24,
};

export const defaultSecurity: SecuritySettings = {
  maskLogs: true,
  restrictPaths: true,
  protectBranches: true,
  allowedPaths: ["handlers/**", "**/*_test.go"],
  deniedPaths: [".github/**"],
  webSearch: false,
  fetchDomains: ["docs.golang.org"],
  repoFetchDomains: {},
};

export function seedEgressRequests(): EgressRequest[] {
  return [
    {
      host: "pkg.go.dev",
      status: "pending",
      firstTaskId: "task_142",
      firstRepo: "my-org/user-service",
      lastTaskId: "task_142",
      lastRepo: "my-org/user-service",
      count: 2,
      firstSeenAt: at(0, "09:42:11"),
      lastSeenAt: at(0, "09:42:15"),
      scope: "",
      scopeTarget: "",
      decidedBy: "",
      decidedAt: null,
      riskWarning: "",
    },
    {
      host: "gist.github.com",
      status: "pending",
      firstTaskId: "task_139",
      firstRepo: "my-org/user-service",
      lastTaskId: "task_139",
      lastRepo: "my-org/user-service",
      count: 1,
      firstSeenAt: at(1, "11:08:50"),
      lastSeenAt: at(1, "11:08:50"),
      scope: "",
      scopeTarget: "",
      decidedBy: "",
      decidedAt: null,
      riskWarning: "誰でも書き込み・公開できる共有サービスまたは一時エンドポイントです。データ持ち出し経路になりうるため慎重に判断してください。",
    },
    {
      host: "docs.golang.org",
      status: "approved",
      firstTaskId: "task_141",
      firstRepo: "my-org/user-service",
      lastTaskId: "task_141",
      lastRepo: "my-org/user-service",
      count: 3,
      firstSeenAt: at(1, "17:02:00"),
      lastSeenAt: at(1, "17:03:00"),
      scope: "global",
      scopeTarget: "",
      decidedBy: "Dev Admin",
      decidedAt: at(1, "17:04:00"),
      riskWarning: "",
    },
  ];
}

export const defaultPreferences: Preferences = {
  language: "ja",
  timezone: "Asia/Tokyo",
  theme: "dark",
  notifyAwaiting: true,
  notifyFailed: true,
  notifyCompleted: false,
  logRetentionDays: 30,
};

export function seedTriggers(): Trigger[] {
  return [
    { id: "web", name: "Web チャット", icon: "chat", condition: "画面の「新しいチャット」からの依頼", kinds: ["coding", "research"], lastRunAt: at(0, "10:05:00"), enabled: true },
    { id: "slack", name: "Slack メンション", icon: "bell", condition: "#dev-alerts と DM での @agent-sandbox", kinds: ["coding", "research"], lastRunAt: at(0, "09:12:00"), enabled: true },
    { id: "github", name: "GitHub Webhook", icon: "branch", condition: "Issue への agent ラベルの付与", kinds: ["coding"], lastRunAt: at(1, "17:03:00"), enabled: true },
    { id: "schedule", name: "定期実行", icon: "calendar", condition: "毎日 02:00、毎週月曜 10:00 など(JST)", kinds: ["coding", "research"], lastRunAt: at(0, "02:00:00"), enabled: true },
    { id: "datadog", name: "Datadog アラート", icon: "alert", condition: "team:user-service の monitor、P2 以上", kinds: ["research"], lastRunAt: at(0, "03:14:00"), enabled: true },
    { id: "webhook", name: "汎用 Webhook", icon: "link", condition: "POST /hooks/{id}(HMAC 署名つき)", kinds: ["research"], lastRunAt: null, enabled: false },
  ];
}

export function seedArtifacts(): Artifact[] {
  return [
    { id: "art_1", kind: "report", title: "user-service のエラー率上昇(03:14 のアラート)", version: 3, source: "タスク #146 ・ Datadog アラート", updatedAt: at(0, "03:21:00") },
    { id: "art_2", kind: "evidence", title: "ページネーション修正前後の一覧画面", version: 1, source: "タスク #142 ・ Web チャット", updatedAt: at(0, "09:42:30") },
    { id: "art_3", kind: "diagram", title: "認証フローのシーケンス図", version: 2, source: "タスク #140 ・ Slack メンション", updatedAt: at(1, "16:40:00") },
    { id: "art_4", kind: "log", title: "テスト失敗時のサンドボックスログ", version: 1, source: "タスク #139 ・ GitHub Webhook", updatedAt: at(1, "11:09:00") },
    { id: "art_5", kind: "report", title: "依存関係の更新レポート", version: 1, source: "タスク #137 ・ 定期実行", updatedAt: at(2, "10:12:00") },
  ];
}

export function seedAutofix(): Autofix[] {
  return [
    { id: "fix_321", number: 321, title: "ページネーションの offset 計算と入力ガードレールを修正", branch: "agent/fix-pagination", reason: "CI 失敗(lint)", status: "awaiting_approval", attempt: 1, maxAttempts: 3, updatedAt: at(0, "10:02:00") },
    { id: "fix_318", number: 318, title: "認証バリデーションを更新", branch: "agent/update-auth-validation", reason: "レビュー指摘 2 件", status: "fixing", attempt: 1, maxAttempts: 3, updatedAt: at(0, "10:11:00") },
    { id: "fix_315", number: 315, title: "DB マイグレーションの整理", branch: "agent/tidy-migrations", reason: "CI 失敗(テスト)", status: "limit_reached", attempt: 3, maxAttempts: 3, updatedAt: at(1, "15:30:00") },
    { id: "fix_312", number: 312, title: "ヘルスチェックのエンドポイントを追加", branch: "agent/add-healthcheck", reason: "CI 失敗(ビルド)", status: "applied", attempt: 2, maxAttempts: 3, updatedAt: at(2, "13:20:00") },
  ];
}

/** バックエンドの progressSteps と同じ段階。状態から導く。 */
function progressSteps(status: TaskStatus): ProgressStep[] {
  const labels = [
    "作業環境を準備する",
    "隔離サンドボックスで修正する",
    "テストを実行する",
    "変更内容の承認を待つ",
    "Pull Request を作成する",
  ];
  const current: Partial<Record<TaskStatus, number>> = {
    queued: 0,
    running: 1,
    testing: 2,
    awaiting_approval: 3,
    approved: 4,
    completed: 5,
    failed: 2,
    discarded: 3,
    expired: 3,
  };
  const at = current[status] ?? 0;
  const stopped = status === "failed" || status === "discarded" || status === "expired";
  return labels.map((label, i) => ({
    label,
    state: i < at ? "done" : i === at && stopped ? "failed" : i === at && at < labels.length ? "active" : "pending",
  }));
}
