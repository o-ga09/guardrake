"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useImperativeHandle, type KeyboardEvent, type Ref } from "react";
import { useForm, useWatch } from "react-hook-form";
import { messageSchema, type MessageRequest } from "@/lib/api/requests";
import type { Permission } from "@/lib/api/schemas";
import { cx } from "./cx";
import { Icon, type IconName } from "./Icon";

export const permissions: Record<Permission, { label: string; description: string }> = {
  ask: { label: "確認しながら編集", description: "変更を反映する前に、毎回承認を求めます" },
  auto_edit: { label: "自動で編集", description: "ファイルの編集は確認なしで反映します。コマンドは確認します" },
  plan: { label: "プランモード", description: "ファイルは変更せず、実行計画だけを作ります" },
  bypass: {
    label: "確認なしで実行(危険)",
    description: "すべての権限確認をスキップします。サンドボックス内でのみ使用してください",
  },
};

export type ComposerHandle = { focus: () => void };

export function Composer({
  chips,
  onSend,
  disabled,
  ref,
}: {
  chips: { icon?: IconName; label: string }[];
  onSend: (message: MessageRequest) => Promise<unknown>;
  disabled?: boolean;
  /** 親から入力欄にフォーカスする。 */
  ref?: Ref<ComposerHandle>;
}) {
  const { register, handleSubmit, control, resetField, setFocus } = useForm<MessageRequest>({
    resolver: zodResolver(messageSchema),
    defaultValues: { text: "", permission: "ask" },
  });
  const [text, permission] = useWatch({ control, name: ["text", "permission"] });
  useImperativeHandle(ref, () => ({ focus: () => setFocus("text") }), [setFocus]);

  const submit = handleSubmit(async (message) => {
    // 失敗したときは入力を残す。
    await onSend(message).then(
      () => resetField("text"),
      () => undefined,
    );
  });

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    // 日本語変換を確定する Enter では送らない。Safari は keyCode 229 だけが手がかり。
    if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing || e.keyCode === 229) return;
    e.preventDefault();
    if (!disabled) void submit();
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-3 rounded-lg border border-border-control bg-surface px-4 py-3">
      <textarea
        rows={2}
        aria-label="エージェントへの依頼"
        placeholder="バグ修正・機能追加・テスト実行を依頼します…(Enter で送信、Shift+Enter で改行)"
        className="w-full resize-none bg-transparent text-body placeholder:text-text-muted"
        onKeyDown={onKeyDown}
        {...register("text")}
      />
      <div className="flex flex-wrap items-center gap-2">
        {/* 添付できる種類と上限が未定義なので、まだ使えない。 */}
        <button type="button" disabled aria-label="ファイルを添付(未対応)" className="p-1 text-text-muted disabled:opacity-45">
          <Icon name="paperclip" />
        </button>
        {chips.map((chip) => (
          <span
            key={chip.label}
            className="inline-flex h-chip items-center gap-2 rounded-sm border border-border bg-surface-raised px-3 font-mono text-code-sm text-text-muted"
          >
            {chip.icon && <Icon name={chip.icon} small />}
            {chip.label}
          </span>
        ))}
        <select
          aria-label="権限レベル"
          title={permissions[permission].description}
          className={cx(
            "h-chip rounded-sm border bg-surface px-2 text-caption",
            permission === "bypass" ? "border-danger-text text-danger-text" : "border-border-control",
          )}
          {...register("permission")}
        >
          {Object.entries(permissions).map(([value, p]) => (
            <option key={value} value={value}>
              権限: {p.label}
            </option>
          ))}
        </select>
        <span className="flex-1" />
        <button
          type="submit"
          disabled={disabled || !text.trim()}
          aria-label="送信"
          className="grid size-control place-items-center rounded-md bg-primary text-on-primary disabled:cursor-not-allowed disabled:opacity-45"
        >
          <Icon name="send" />
        </button>
      </div>
      <p className={cx("text-caption", permission === "bypass" ? "text-danger-text" : "text-text-muted")}>
        {permissions[permission].description}。どの権限でも、PR の作成には承認が必要です。権限レベルは、まだ実行に反映されません。
      </p>
    </form>
  );
}
