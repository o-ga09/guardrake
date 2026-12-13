import { respond } from "@/lib/mock/respond";
import { store } from "@/lib/mock/store";

export const GET = (_: Request, { params }: { params: Promise<{ id: string }> }) =>
  respond(async () => store().find((await params).id));
