import { respond } from "@/lib/mock/respond";
import { store } from "@/lib/mock/store";

export const GET = () =>
  respond(() => {
    const tasks = store().all();
    const active = tasks.find((t) => ["awaiting_approval", "running", "testing", "queued"].includes(t.status));
    return {
      ...store().stats(),
      activeTaskId: active?.id ?? null,
      awaiting: tasks.filter((t) => t.status === "awaiting_approval").map((t) => ({ id: t.id, repo: t.repo })),
      llmCostUsd: 0.64,
    };
  });
