import { securitySettingsSchema } from "@/lib/api/schemas";
import { respond } from "@/lib/mock/respond";
import { store } from "@/lib/mock/store";

export const GET = () => respond(() => ({ settings: store().settings.security, audit: store().audit }));

export const PUT = (request: Request) =>
  respond(async () => {
    store().settings.security = securitySettingsSchema.parse(await request.json());
  });
