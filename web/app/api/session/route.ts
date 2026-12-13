import { image, model, repositories } from "@/lib/mock/data";
import { respond } from "@/lib/mock/respond";
import { store } from "@/lib/mock/store";

export const GET = () =>
  respond(() => ({
    user: { name: "Dev Admin", initials: "DA" },
    region: "ap-northeast-1(東京)",
    sandboxImage: `goccy/${image}`,
    model,
    slackChannel: "#dev-alerts",
    runningSandboxes: store()
      .all()
      .filter((t) => t.status === "running" || t.status === "testing").length,
    repositories,
  }));
