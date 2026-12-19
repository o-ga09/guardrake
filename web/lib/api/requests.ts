import { z } from "zod";
import { egressScopeSchema, permissionSchema } from "./schemas";

// リクエストの形。フォームの入力チェックと API の受付の両方で使う。

/** POST /tasks。backend/api.go が受け付ける。 */
export const createTaskSchema = z.object({
  repo: z.string().min(1, "リポジトリを選択してください"),
  // backend/git.go の validBranch と同じ条件。
  branch: z
    .string()
    .min(1, "ベースブランチを入力してください")
    .max(200, "ブランチ名が長すぎます")
    .refine((b) => /^[A-Za-z0-9_][A-Za-z0-9._/-]*$/.test(b) && !b.includes("..") && !b.endsWith("/"), "ブランチ名を確かめてください"),
  prompt: z.string().trim().min(1, "指示を入力してください").max(10_000, "指示は 10,000 文字以内で入力してください"),
  timeout_minutes: z.union([z.literal(5), z.literal(10), z.literal(30)]).optional(),
  title: z.string().trim().min(1, "タスクのタイトルを入力してください").max(100, "タイトルは 100 文字以内で入力してください"),
  origin: z.string().trim().max(300, "起点は 300 文字以内で入力してください"),
  run_tests: z.boolean(),
  slack_notify: z.boolean(),
  permission: permissionSchema.optional(),
});
export type CreateTaskRequest = z.infer<typeof createTaskSchema>;

export const messageSchema = z.object({
  text: z.string().trim().min(1).max(10_000),
  permission: permissionSchema,
});
export type MessageRequest = z.infer<typeof messageSchema>;

export const decideEgressRequestSchema = z.discriminatedUnion("decision", [
  z.object({
    decision: z.literal("allow"),
    scope: egressScopeSchema,
    taskId: z.string().optional(),
    repo: z.string().optional(),
  }),
  z.object({
    decision: z.literal("deny"),
  }),
]);
export type DecideEgressRequest = z.infer<typeof decideEgressRequestSchema>;
