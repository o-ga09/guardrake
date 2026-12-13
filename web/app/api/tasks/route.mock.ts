import { createTaskSchema } from "@/lib/api/requests";
import { respond } from "@/lib/mock/respond";
import { store } from "@/lib/mock/store";

export const GET = (request: Request) =>
  respond(() => {
    const params = new URL(request.url).searchParams;
    return store().list({
      status: params.get("status"),
      q: params.get("q"),
      repo: params.get("repo"),
      page: Number(params.get("page")),
    });
  });

// 本物の受付(backend/ingest.go)と同じく、202 でタスク ID を本文に返す。
export const POST = (request: Request) =>
  respond(async () => new Response(store().create(createTaskSchema.parse(await request.json())), { status: 202 }));
