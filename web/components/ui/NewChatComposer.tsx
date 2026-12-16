"use client";

import { useId } from "react";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { createTaskSchema } from "@/lib/api/requests";
import { permissionSchema, type Permission } from "@/lib/api/schemas";
import { permissions } from "./Composer";
import { cx } from "./cx";
import { Icon } from "./Icon";

const schema = z.object({
  repo: createTaskSchema.shape.repo,
  branch: createTaskSchema.shape.branch,
  prompt: createTaskSchema.shape.prompt,
  permission: permissionSchema,
});
export type NewChatValues = { repo: string; branch: string; prompt: string; permission: Permission };

const control = "h-control-sm rounded-sm border border-border-control bg-surface px-2 text-body-sm";

/** 新しいチャットの入力欄。Enter は改行で、⌘(Ctrl)+Enter で送る。 */
export function NewChatComposer({
  repositories,
  model,
  pending,
  onSend,
}: {
  repositories: { name: string; branches: string[] }[];
  model: string;
  pending?: boolean;
  onSend: (values: NewChatValues) => void;
}) {
  const id = useId();
  const first = repositories[0];
  const { register, handleSubmit, control: form } = useForm<NewChatValues>({
    resolver: zodResolver(schema),
    defaultValues: { repo: first?.name ?? "", branch: first?.branches[0] ?? "main", prompt: "", permission: "ask" },
  });
  const [repo, prompt, permission] = useWatch({ control: form, name: ["repo", "prompt", "permission"] });
  const branches = repositories.find((r) => r.name === repo)?.branches ?? [];
  const submit = handleSubmit(onSend);

  return (
    <form
      onSubmit={submit}
      className="flex w-full max-w-message flex-col gap-3 rounded-lg border border-border-control bg-surface-raised px-4 py-3 md:max-w-chat"
    >
      <div className="flex flex-wrap items-center gap-2">
        <select aria-label="リポジトリ" className={cx(control, "border-primary-text bg-primary-tint font-mono text-primary-text")} {...register("repo")}>
          {repositories.map((r) => (
            <option key={r.name} value={r.name}>
              {r.name}
            </option>
          ))}
        </select>
        {/* 候補にない名前も入力できる。 */}
        <input aria-label="ブランチ" list={`${id}-branches`} className={cx(control, "w-36 font-mono")} {...register("branch")} />
        <datalist id={`${id}-branches`}>
          {branches.map((b) => (
            <option key={b} value={b} />
          ))}
        </datalist>
      </div>
      <textarea
        rows={3}
        aria-label="エージェントへの依頼"
        placeholder="どんな作業をしますか?"
        className="w-full resize-none bg-transparent text-body placeholder:text-text-muted"
        onKeyDown={(e) => {
          // 日本語変換を確定する Enter では送らない。
          if (e.key !== "Enter" || !(e.metaKey || e.ctrlKey) || e.nativeEvent.isComposing || e.keyCode === 229) return;
          e.preventDefault();
          if (!pending) void submit();
        }}
        {...register("prompt")}
      />
      <div className="flex flex-wrap items-center gap-2">
        {/* 添付できる種類と上限が未定義なので、まだ使えない。 */}
        <button type="button" disabled aria-label="ファイルを添付(未対応)" className="p-1 text-text-muted disabled:opacity-45">
          <Icon name="paperclip" />
        </button>
        <span className="flex-1" />
        <select aria-label="作業の種類" className={control}>
          <option>コーディング</option>
          <option disabled>調査(未対応)</option>
          <option disabled>PR 自動修正(未対応)</option>
        </select>
        <select aria-label="モデル" className={control}>
          <option>{model}</option>
        </select>
        <select
          aria-label="権限レベル"
          title={permissions[permission].description}
          className={cx(control, permission === "bypass" && "border-danger-text text-danger-text")}
          {...register("permission")}
        >
          {Object.entries(permissions).map(([value, p]) => (
            <option key={value} value={value}>
              権限: {p.label}
            </option>
          ))}
        </select>
        <button
          type="submit"
          disabled={pending || !prompt.trim()}
          aria-label="送信"
          className="grid size-control place-items-center rounded-md bg-primary text-on-primary disabled:cursor-not-allowed disabled:opacity-45"
        >
          <Icon name="send" />
        </button>
      </div>
    </form>
  );
}
