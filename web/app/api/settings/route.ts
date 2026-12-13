import { preferencesSchema } from "@/lib/api/schemas";
import { at } from "@/lib/mock/data";
import { respond } from "@/lib/mock/respond";
import { store } from "@/lib/mock/store";

export const GET = () =>
  respond(() => ({
    preferences: store().settings.preferences,
    region: "ap-northeast-1(東京)",
    members: [
      { name: "Dev Admin", role: "admin", lastActiveAt: at(0, "09:41:00") },
      { name: "Reviewer", role: "approver", lastActiveAt: at(1, "17:06:00") },
      { name: "Guest", role: "viewer", lastActiveAt: at(4, "10:00:00") },
    ],
  }));

export const PUT = (request: Request) =>
  respond(async () => {
    store().settings.preferences = preferencesSchema.parse(await request.json());
  });
