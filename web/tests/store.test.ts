// @vitest-environment node
import { describe, expect, it } from "vitest";
import { createStore } from "@/lib/mock/store";

const request = {
  repo: "my-org/auth-api",
  branch: "main",
  title: "直す",
  prompt: "直してください",
  origin: "",
  run_tests: true,
  slack_notify: true,
};

describe("モックの API", () => {
  it("承認すると完了になり、二度目の承認は拒む", () => {
    const store = createStore();
    store.approve("task_142");
    expect(store.find("task_142")).toMatchObject({ status: "completed", approval: { by: "Dev Admin" } });
    expect(() => store.approve("task_142")).toThrow("この操作はできません");
  });

  it("失敗したタスクは承認できず、再試行できる", () => {
    const store = createStore();
    expect(() => store.approve("task_139")).toThrow();
    store.retry("task_139");
    expect(store.find("task_139").status).toBe("queued");
  });

  it("受け付けたタスクは、稼働中を経て承認待ちになる", () => {
    let now = Date.now();
    const store = createStore(() => now);
    const id = store.create(request);
    expect(store.find(id).status).toBe("queued");
    now += 3_000;
    expect(store.find(id).status).toBe("running");
    now += 9_000;
    expect(store.find(id).status).toBe("awaiting_approval");
  });

  it("対象外のリポジトリは受け付けない", () => {
    expect(() => createStore().create({ ...request, repo: "other/repo" })).toThrow();
  });

  it("一覧は 8 件ずつで、状態と語で絞り込める", () => {
    const store = createStore();
    expect(store.list({}).items).toHaveLength(8);
    expect(store.list({ page: 99 }).page).toBe(2);
    expect(store.list({ status: "failed" }).items.map((t) => t.id)).toEqual(["task_139", "task_135"]);
    expect(store.list({ q: "#141" }).total).toBe(1);
  });
});
