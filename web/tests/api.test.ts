// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "@/lib/api/client";
import { pathsSchema } from "@/lib/paths";
import { dateTime, duration } from "@/lib/format";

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

  it("空の条件はクエリに含めない", async () => {
    const fetch = stub(new Response("", { status: 500 }));
    await expect(api.tasks({ q: "", repo: "a/b", page: 2 })).rejects.toThrow();
    expect(fetch.mock.calls[0][0]).toBe("/api/tasks?repo=a%2Fb&page=2");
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

  it("パスの入力はリポジトリの外を指せない", () => {
    expect(pathsSchema.parse(" handlers/** \n\n")).toEqual(["handlers/**"]);
    expect(pathsSchema.safeParse("../secret").success).toBe(false);
  });
});
