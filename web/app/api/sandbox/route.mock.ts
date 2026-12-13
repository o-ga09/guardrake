import { sandboxSettingsSchema } from "@/lib/api/schemas";
import { memoryLimitMiB } from "@/lib/mock/data";
import { respond } from "@/lib/mock/respond";
import { store } from "@/lib/mock/store";

export const GET = () =>
  respond(() => ({
    settings: store().settings.sandbox,
    platform: "AWS Lambda(ARM64、provided.al2023)",
    region: "ap-northeast-1(東京)",
    memoryLimitMiB,
    running: store()
      .all()
      .filter((t) => t.status === "running" || t.status === "testing")
      .map((t) => ({
        id: t.sandbox.id,
        taskId: t.id,
        memoryMiB: t.sandbox.memoryMiB ?? 0,
        durationSeconds: Math.max(0, Math.round((Date.now() - Date.parse(t.requestedAt)) / 1000)),
        status: t.status,
      })),
  }));

export const PUT = (request: Request) =>
  respond(async () => {
    store().settings.sandbox = sandboxSettingsSchema.parse(await request.json());
  });
