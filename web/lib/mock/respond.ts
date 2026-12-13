import { z } from "zod";
import { MockError } from "./store";

export async function respond(body: () => unknown | Promise<unknown>): Promise<Response> {
  try {
    const result = await body();
    if (result instanceof Response) return result;
    return result === undefined ? new Response(null, { status: 204 }) : Response.json(result);
  } catch (error) {
    if (error instanceof MockError) return new Response(error.message, { status: error.status });
    if (error instanceof z.ZodError || error instanceof SyntaxError) {
      return new Response("リクエストの形式が正しくありません", { status: 400 });
    }
    throw error;
  }
}
