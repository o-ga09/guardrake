import { z } from "zod";
import { permissionSchema } from "./schemas";

// リクエストの形。フォームの入力チェックと API の受付の両方で使う。

/** POST /tasks。バックエンド(backend/ingest.go)が読むのは最初の 4 項目。 */
export const createTaskSchema = z.object({
  repo: z.string().min(1, "リポジトリを選択してください"),
  branch: z.string().min(1, "ベースブランチを選択してください"),
  prompt: z.string().trim().min(1, "指示を入力してください").max(10_000, "指示は 10,000 文字以内で入力してください"),
  timeout_minutes: z.union([z.literal(5), z.literal(10), z.literal(30)]).optional(),
  title: z.string().trim().min(1, "タスクのタイトルを入力してください").max(100, "タイトルは 100 文字以内で入力してください"),
  origin: z.string().trim().max(300, "起点は 300 文字以内で入力してください"),
  run_tests: z.boolean(),
  slack_notify: z.boolean(),
});
export type CreateTaskRequest = z.infer<typeof createTaskSchema>;

export const messageSchema = z.object({
  text: z.string().trim().min(1).max(10_000),
  permission: permissionSchema,
});
export type MessageRequest = z.infer<typeof messageSchema>;
