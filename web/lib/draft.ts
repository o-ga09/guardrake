import { createTaskSchema, type CreateTaskRequest } from "./api/requests";
import { z } from "zod";

const key = "guardrake.draft";

// 下書きは入力の途中でも保存するので、必須の条件は確かめない。
const draftSchema = z.object({
  ...createTaskSchema.shape,
  title: z.string(),
  prompt: z.string(),
  origin: z.string(),
});

export const saveDraft = (values: CreateTaskRequest) => localStorage.setItem(key, JSON.stringify(values));
export const clearDraft = () => localStorage.removeItem(key);

export function loadDraft(): CreateTaskRequest | undefined {
  try {
    return draftSchema.parse(JSON.parse(localStorage.getItem(key) ?? "null"));
  } catch {
    return undefined;
  }
}
