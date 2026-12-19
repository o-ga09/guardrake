// モックの API(handlers.ts)が持つ状態。
import type { CreateTaskRequest, DecideEgressRequest, MessageRequest } from "../api/requests";
import type { ClaudeAccount, EgressRequest, Security, Task, TaskList, TaskStatus } from "../api/schemas";
import { at, blankTask, defaultPreferences, defaultSandbox, defaultSecurity, repositories, seedEgressRequests, seedTasks } from "./data";

export class MockError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

export function createStore(now: () => number = Date.now) {
  const tasks: Task[] = seedTasks();
  /** 受け付けたタスクの開始時刻。時間の経過で状態を進める。 */
  const started = new Map<string, number>();
  let lastId = 142;
  const audit: Security["audit"] = [
    { id: "a1", at: at(0, "09:42:19"), action: "サンドボックスを破棄", target: "vm-042", actor: "システム", result: "done" },
    { id: "a2", at: at(0, "09:42:10"), action: "サンドボックスを起動", target: "vm-042", actor: "システム", result: "done" },
    { id: "a3", at: at(0, "09:41:58"), action: "タスクを開始", target: "#142", actor: "Dev Admin", result: "done" },
    { id: "a4", at: at(1, "17:06:00"), action: "PR をマージ", target: "#320", actor: "Dev Admin", result: "done" },
    { id: "a5", at: at(1, "11:09:00"), action: "外部ネットワークへの接続を遮断", target: "vm-039", actor: "システム", result: "blocked" },
    { id: "a6", at: at(1, "11:09:00"), action: "テスト失敗でタスクを停止", target: "#139", actor: "システム", result: "failed" },
  ];
  const settings = {
    sandbox: { ...defaultSandbox },
    security: {
      ...defaultSecurity,
      fetchDomains: [...defaultSecurity.fetchDomains],
      repoFetchDomains: { ...defaultSecurity.repoFetchDomains },
    },
    preferences: { ...defaultPreferences },
  };
  const egressRequests: EgressRequest[] = seedEgressRequests();

  const iso = () => new Date(now()).toISOString();
  const record = (action: string, target: string) =>
    audit.unshift({ id: `a${audit.length + 1}`, at: iso(), action, target, actor: "Dev Admin", result: "done" });

  let login: ClaudeAccount = { status: "logged_out", url: "", error: "", loggedIn: false, loggedInAt: "" };
  let loginStarted = 0;

  /** 受付から 3 秒で稼働中、12 秒で承認待ちにする。 */
  function advance() {
    for (const [id, since] of started) {
      const task = tasks.find((t) => t.id === id)!;
      const elapsed = now() - since;
      if (elapsed >= 3_000 && task.status === "queued") {
        task.status = "running";
        task.sandbox = { ...task.sandbox, cpuPercent: 85, memoryMiB: 1024 };
        task.logs = [{ time: "00:00:03", tag: "HOST", text: `ワークスペースをマウント(${task.repo})` }];
        task.tests = [{ name: "go test ./...", result: "running" }];
        task.updatedAt = iso();
      }
      if (elapsed >= 12_000 && task.status === "running") {
        task.status = "awaiting_approval";
        task.note = "承認を待っています";
        task.durationSeconds = 9;
        task.sandbox = { ...task.sandbox, cpuPercent: 0 };
        task.logs.push({ time: "00:00:12", tag: "HOST", text: "差分を生成。サンドボックスを破棄し、承認を待機中" });
        task.tests = [{ name: "go test ./...", result: "passed" }];
        task.changes = ["依頼の内容に沿って修正(モックの結果)"];
        task.diffs = [{ file: "main.go", lines: ["@@ -1,3 +1,4 @@", " package main", "+// モックの差分"] }];
        task.files = [{ path: "main.go", added: 1, removed: 0 }];
        task.updatedAt = iso();
        started.delete(id);
      }
    }
  }

  function find(id: string): Task {
    advance();
    const task = tasks.find((t) => t.id === id);
    if (!task) throw new MockError(404, "タスクが見つかりません");
    return task;
  }

  function require(task: Task, ...allowed: TaskStatus[]) {
    if (!allowed.includes(task.status)) throw new MockError(409, "今の状態ではこの操作はできません");
  }

  function restart(task: Task) {
    Object.assign(task, { status: "queued", note: "", failure: null, diffs: [], files: [], changes: [], logs: [], tests: [] });
    task.updatedAt = iso();
    started.set(task.id, now());
  }

  function stats() {
    advance();
    const finished = tasks.filter((t) => t.status === "completed" || t.status === "failed");
    const failures = finished.filter((t) => t.status === "failed").length;
    const durations = tasks.flatMap((t) => (t.durationSeconds === null ? [] : [t.durationSeconds]));
    return {
      runs: finished.length,
      failures,
      successRate: finished.length ? (finished.length - failures) / finished.length : null,
      averageSeconds: durations.length ? Math.round(durations.reduce((a, b) => a + b, 0) / durations.length) : null,
    };
  }

  return {
    settings,
    audit,
    egressRequests,
    find,
    stats,

    all(): Task[] {
      advance();
      return tasks;
    },

    list(filter: { status?: string | null; q?: string | null; repo?: string | null; page?: number }): TaskList {
      advance();
      const q = filter.q?.trim().toLowerCase();
      const matched = tasks.filter(
        (t) =>
          (!filter.status ||
            t.status === filter.status ||
            // 「稼働中」のタブはテスト中と待機中も含む。
            (filter.status === "running" && (t.status === "testing" || t.status === "queued"))) &&
          (!filter.repo || t.repo === filter.repo) &&
          (!q || `${t.id} #${t.id.slice(5)} ${t.title} ${t.note} ${t.repo}`.toLowerCase().includes(q)),
      );
      const perPage = 8;
      const last = Math.max(1, Math.ceil(matched.length / perPage));
      const page = Math.min(Math.max(1, Math.trunc(filter.page || 1)), last);
      const { successRate, averageSeconds } = stats();
      return {
        items: matched.slice((page - 1) * perPage, page * perPage),
        total: matched.length,
        page,
        perPage,
        stats: { awaiting: tasks.filter((t) => t.status === "awaiting_approval").length, successRate, averageSeconds },
      };
    },

    claude(): ClaudeAccount {
      if (login.status === "starting" && now() - loginStarted >= 2_000) {
        login = { ...login, status: "waiting_code", url: "https://claude.ai/oauth/authorize?mock" };
      }
      return login;
    },

    startClaudeLogin(): void {
      loginStarted = now();
      login = { ...login, status: "starting", url: "", error: "" };
      record("Claude のログインを開始", "claude");
    },

    sendClaudeCode(): void {
      if (login.status !== "waiting_code") throw new MockError(409, "今の状態ではこの操作はできません");
      login = { status: "done", url: "", error: "", loggedIn: true, loggedInAt: iso() };
    },

    logoutClaude(): void {
      login = { status: "logged_out", url: "", error: "", loggedIn: false, loggedInAt: "" };
      record("Claude からログアウト", "claude");
    },

    create(request: CreateTaskRequest): string {
      const repo = repositories.find((r) => r.name === request.repo);
      if (!repo?.branches.includes(request.branch)) throw new MockError(400, "対象外のリポジトリかブランチです");
      const id = `task_${++lastId}`;
      const task = blankTask(id, request.title, "queued", iso(), {
        repo: request.repo,
        branch: request.branch,
        prompt: request.prompt,
        origin: request.origin || null,
        slackNotify: request.slack_notify,
        workBranch: `agent/task-${lastId}`,
      });
      tasks.unshift(task);
      started.set(id, now());
      record("タスクを開始", `#${lastId}`);
      return id;
    },

    approve(id: string) {
      const task = find(id);
      require(task, "awaiting_approval");
      const pr = 320 + Number(id.slice(5)) - 141;
      Object.assign(task, {
        status: "completed",
        note: `PR #${pr}`,
        updatedAt: iso(),
        approval: { by: "Dev Admin", at: iso() },
        pullRequest: { number: pr, url: `https://github.com/${task.repo}/pull/${pr}`, title: task.title },
      });
      task.sandbox = { ...task.sandbox, cpuPercent: null, memoryMiB: null };
      record("PR を作成", `#${pr}`);
    },

    retry(id: string) {
      const task = find(id);
      require(task, "failed", "awaiting_approval", "expired");
      restart(task);
      record("再試行を依頼", `#${id.slice(5)}`);
    },

    discard(id: string) {
      const task = find(id);
      require(task, "failed", "awaiting_approval", "expired");
      Object.assign(task, { status: "discarded", note: "破棄しました", updatedAt: iso(), diffs: [] });
      task.sandbox = { ...task.sandbox, cpuPercent: null, memoryMiB: null };
      record("タスクを破棄", `#${id.slice(5)}`);
    },

    message(id: string, message: MessageRequest) {
      const task = find(id);
      require(task, "failed", "awaiting_approval", "expired");
      task.messages.push({ text: message.text, at: iso() });
      restart(task);
      record("修正を依頼", `#${id.slice(5)}`);
    },

    decideEgressRequest(host: string, body: DecideEgressRequest) {
      const req = egressRequests.find((r) => r.host === host.toLowerCase());
      if (!req) throw new MockError(404, "申請が見つかりません");
      req.decidedBy = "Dev Admin";
      req.decidedAt = iso();
      if (body.decision === "deny") {
        req.status = "denied";
        req.scope = "";
        req.scopeTarget = "";
        record("通信先を拒否", req.host);
        return;
      }
      req.status = "approved";
      req.scope = body.scope;
      if (body.scope === "global") {
        req.scopeTarget = "";
        if (!settings.security.fetchDomains.includes(req.host)) {
          settings.security.fetchDomains = [...settings.security.fetchDomains, req.host];
        }
        record("通信先を許可", `${req.host} (すべて)`);
      } else if (body.scope === "repo") {
        const repo = body.repo || req.lastRepo || req.firstRepo;
        if (!repositories.some((r) => r.name === repo)) throw new MockError(400, "対象外のリポジトリです");
        req.scopeTarget = repo;
        const current = settings.security.repoFetchDomains[repo] ?? [];
        if (!current.includes(req.host)) {
          settings.security.repoFetchDomains = { ...settings.security.repoFetchDomains, [repo]: [...current, req.host] };
        }
        record("通信先を許可", `${req.host} (リポジトリ: ${repo})`);
      } else {
        const taskId = body.taskId || req.lastTaskId || req.firstTaskId;
        find(taskId);
        req.scopeTarget = taskId;
        record("通信先を許可", `${req.host} (タスク #${taskId.replace(/^task_/, "")})`);
      }
    },
  };
}

export type Store = ReturnType<typeof createStore>;
