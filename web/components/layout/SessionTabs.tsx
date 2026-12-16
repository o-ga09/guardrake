"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect } from "react";
import { useTasks } from "@/lib/api/hooks";
import { sessions } from "@/lib/store";
import { taskHref, taskNumber } from "@/lib/format";
import { cx } from "../ui/cx";
import { Icon } from "../ui/Icon";

/** 開いているチャットセッションのタブ。current は表示中のタスク ID、新しいチャットなら "new"。 */
export function SessionTabs({ current }: { current: string }) {
  const router = useRouter();
  const open = sessions.use();
  const titles = new Map(useTasks({}).data?.items.map((t) => [t.id, t.title]));

  useEffect(() => {
    if (current !== "new") sessions.add(current);
  }, [current]);

  const close = (id: string) => {
    const rest = open.filter((i) => i !== id);
    sessions.remove(id);
    if (id === current) router.push(rest.length > 0 ? taskHref(rest[rest.length - 1]) : "/chat");
  };

  // 開いた直後は、保存した一覧に表示中のセッションがまだ入っていない。
  const ids = current === "new" || open.includes(current) ? open : [...open, current];

  return (
    <div role="tablist" aria-label="チャットセッション" className="flex items-end gap-1 overflow-x-auto border-b border-border bg-surface px-8 pt-2">
      {ids.map((id) => (
        <div
          key={id}
          className={cx(
            "-mb-px flex h-nav w-sidebar flex-none items-center gap-2 rounded-t-md border border-b-0 pr-2 pl-3",
            id === current ? "border-border bg-bg text-text" : "border-transparent text-text-muted",
          )}
        >
          <Link
            role="tab"
            aria-selected={id === current}
            href={taskHref(id)}
            className="min-w-0 flex-1 truncate text-body-sm font-medium"
          >
            {titles.get(id) ?? taskNumber(id)}
          </Link>
          <button
            type="button"
            aria-label={`${taskNumber(id)} を閉じる`}
            onClick={() => close(id)}
            className="grid size-6 flex-none place-items-center rounded-sm text-text-muted hover:bg-surface-raised"
          >
            <Icon name="close" small />
          </button>
        </div>
      ))}
      <Link
        role="tab"
        aria-selected={current === "new"}
        href="/chat"
        className={cx(
          "-mb-px flex h-nav flex-none items-center gap-2 rounded-t-md border border-b-0 px-3 text-body-sm font-medium",
          current === "new" ? "border-border bg-bg text-text" : "border-transparent text-primary-text",
        )}
      >
        <Icon name="plus" small />
        新しいチャット
      </Link>
    </div>
  );
}
