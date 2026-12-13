import { messageSchema } from "@/lib/api/requests";
import { respond } from "@/lib/mock/respond";
import { MockError, store } from "@/lib/mock/store";

export const POST = (request: Request, { params }: { params: Promise<{ id: string; action: string }> }) =>
  respond(async () => {
    const { id, action } = await params;
    switch (action) {
      case "approve":
        return store().approve(id);
      case "retry":
        return store().retry(id);
      case "discard":
        return store().discard(id);
      case "messages":
        return store().message(id, messageSchema.parse(await request.json()));
      default:
        throw new MockError(404, "not found");
    }
  });
