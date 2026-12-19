// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "@/lib/api/client";
import { pathsSchema } from "@/lib/paths";
import { dateTime, duration, taskHref } from "@/lib/format";
import { returnPath, safePictureUrl } from "@/lib/auth";
import { createTaskSchema } from "@/lib/api/requests";

afterEach(() => vi.unstubAllGlobals());

const stub = (response: Response) => {
  const fetch = vi.fn().mockResolvedValue(response);
  vi.stubGlobal("fetch", fetch);
  return fetch;
};

describe("API クライアント", () => {
  it("受付の応答は本文のタスク ID", async () => {
    stub(new Response("task_143", { status: 202 }));
    await expect(api.createTask({} as never)).resolves.toBe("task_143");
  });

  it("失敗の応答は状態コードと本文を持つ例外にする", async () => {
    stub(new Response("not authorized", { status: 401 }));
    await expect(api.task("task_1")).rejects.toEqual(new ApiError(401, "not authorized"));
  });

  it("形の違う応答は受け付けない", async () => {
    stub(Response.json({ unexpected: true }));
    await expect(api.dashboard()).rejects.toThrow();
  });

  it("承認は表示した差分を指定する", async () => {
    const fetch = stub(new Response(null, { status: 204 }));
    await api.approveTask({ taskId: "task_1", patchSha256: "abc" });
    expect(fetch.mock.calls[0][0]).toBe("/api/tasks/task_1/approve");
    expect(fetch.mock.calls[0][1].body).toBe('{"patch_sha256":"abc"}');
  });

  it("空の条件はクエリに含めない", async () => {
    const fetch = stub(new Response("", { status: 500 }));
    await expect(api.tasks({ q: "", repo: "a/b", page: 2 })).rejects.toThrow();
    expect(fetch.mock.calls[0][0]).toBe("/api/tasks?repo=a%2Fb&page=2");
  });

  it("通信先の許可判定はホストをパスにして送る", async () => {
    const fetch = stub(new Response(null, { status: 204 }));
    await api.decideEgressRequest({ host: "pkg.go.dev", decision: "allow", scope: "repo", repo: "o-ga09/sample" });
    expect(fetch.mock.calls[0][0]).toBe("/api/egress-requests/pkg.go.dev");
    expect(fetch.mock.calls[0][1].method).toBe("POST");
    expect(JSON.parse(fetch.mock.calls[0][1].body as string)).toEqual({
      decision: "allow",
      scope: "repo",
      repo: "o-ga09/sample",
    });
  });
});

describe("表示の形式", () => {
  it("時間と日時", () => {
    expect(duration(82)).toBe("1m 22s");
    const now = new Date("2026-12-13T12:00:00+09:00");
    expect(dateTime("2026-12-13T09:42:00+09:00", now)).toBe("今日 09:42");
    expect(dateTime("2026-12-12T17:05:00+09:00", now)).toBe("昨日 17:05");
    expect(dateTime("2026-12-10T16:40:00+09:00", now)).toBe("12/10 16:40");
  });

  it("タスクの画面は ID をクエリで渡す", () => {
    expect(taskHref("task_1")).toBe("/chat/detail?id=task_1");
  });

  it("サインイン後の戻り先は、このサイトの中に限る", () => {
    expect(returnPath("/tasks?page=2")).toBe("/tasks?page=2");
    for (const state of ["//evil.example", "/\\evil.example", "https://evil.example", undefined]) {
      expect(returnPath(state)).toBe("/");
    }
  });

  it("プロフィール画像は https の URL だけを使う", () => {
    expect(safePictureUrl("https://lh3.googleusercontent.com/a/x=s96-c")).toBe("https://lh3.googleusercontent.com/a/x=s96-c");
    for (const value of ["http://example.com/a.png", "javascript:alert(1)", "data:image/png;base64,AA", "not a url", 1, undefined]) {
      expect(safePictureUrl(value)).toBeUndefined();
    }
  });

  it("git がオプションや範囲と読むブランチ名は受け付けない", () => {
    const branch = createTaskSchema.shape.branch;
    expect(branch.safeParse("release/v1.2").success).toBe(true);
    for (const name of ["-x", "a..b", "a/", "a b"]) expect(branch.safeParse(name).success).toBe(false);
  });

  it("パスの入力はリポジトリの外を指せない", () => {
    expect(pathsSchema.parse(" handlers/** \n\n")).toEqual(["handlers/**"]);
    expect(pathsSchema.safeParse("../secret").success).toBe(false);
  });
});
