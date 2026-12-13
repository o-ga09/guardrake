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

/** 1 行に 1 つのドメイン名を配列にする。backend/settings.go の domainName と同じ条件。 */
export const domainsSchema = z
  .string()
  .transform((text) => text.split("\n").map((line) => line.trim().toLowerCase()).filter(Boolean))
  .pipe(
    z
      .array(z.string().max(253).regex(/^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$/, "ドメイン名を入力してください(例: pkg.go.dev)"))
      .max(20, "20 行以内で入力してください"),
  );
