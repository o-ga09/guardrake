import { setupServer } from "msw/node";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { api, ApiError } from "@/lib/api/client";
import { createHandlers } from "@/lib/mock/handlers";

const server = setupServer(...createHandlers());

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());

describe("モックの API の応答", () => {
  // クライアントが Zod で確かめるので、呼べれば本物と同じ形。
  it("すべての画面の形に合う", async () => {
    await Promise.all([
      api.session(),
      api.dashboard(),
      api.tasks({}),
      api.task("task_142"),
      api.sandbox(),
      api.security(),
      api.settings(),
      api.integrations(),
    ]);
  });

  it("承認の操作が状態に反映される", async () => {
    await api.approveTask({ taskId: "task_142", patchSha256: "mock-task_142" });
    await expect(api.task("task_142")).resolves.toMatchObject({ status: "completed" });
    await expect(api.approveTask({ taskId: "task_142", patchSha256: "x" })).rejects.toBeInstanceOf(ApiError);
  });
});
