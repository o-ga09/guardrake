import { z } from "zod";

/** 1 行に 1 つのパスを配列にする。 */
export const pathsSchema = z
  .string()
  .transform((text) => text.split("\n").map((line) => line.trim()).filter(Boolean))
  .pipe(
    z
      .array(
        z
          .string()
          .max(200, "1 行は 200 文字以内で入力してください")
          .refine((p) => !p.startsWith("/") && !p.split("/").includes(".."), "リポジトリ内の相対パスを入力してください"),
      )
      .max(50, "50 行以内で入力してください"),
  );
