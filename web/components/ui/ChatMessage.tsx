import type { ReactNode } from "react";
import { cx } from "./cx";
import { Icon } from "./Icon";

export function ChatMessage({ role, time, children }: { role: "user" | "agent"; time?: string; children: ReactNode }) {
  const user = role === "user";
  return (
    <article aria-label={user ? "あなたの発言" : "エージェントの発言"} className={cx("flex items-start gap-3", user && "flex-row-reverse")}>
      <span
        className={cx(
          "grid size-nav shrink-0 place-items-center rounded-pill border border-border",
          user ? "bg-violet-tint text-violet-text" : "bg-surface-raised text-primary-text",
        )}
      >
        <Icon name={user ? "user" : "bot"} />
      </span>
      <div
        className={cx(
          "flex max-w-message min-w-0 flex-col gap-3 rounded-lg border border-border px-5 py-4",
          user ? "bg-primary-tint" : "bg-surface-raised",
        )}
      >
        {children}
        {time && <span className="self-end text-caption text-text-muted">{time}</span>}
      </div>
    </article>
  );
}

/** 発言の本文。改行を保つ。 */
export function Prose({ children }: { children: string }) {
  return <p className="text-body break-words whitespace-pre-wrap">{children}</p>;
}
