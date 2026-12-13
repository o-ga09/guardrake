"use client";

import { useState } from "react";
import type { LogLine } from "@/lib/api/schemas";
import { cx } from "./cx";
import { Icon } from "./Icon";

const tags: Record<LogLine["tag"], string> = {
  HOST: "text-text-muted",
  LLM: "text-primary-text",
  SANDBOX: "text-violet-text",
  SYSTEM: "text-warning-text",
};

/** 行は折り返さず、横にスクロールする(dashboard.md)。 */
export function LogConsole({
  title,
  meta,
  lines,
  status,
  failed,
}: {
  title: string;
  meta?: string;
  lines: LogLine[];
  status?: string;
  failed?: boolean;
}) {
  const [open, setOpen] = useState(true);
  return (
    <div className="min-w-0 overflow-hidden rounded-md border border-border bg-surface-sunken">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="flex w-full items-center gap-3 bg-surface-raised px-4 py-2 text-left"
      >
        <span className="text-primary-text">
          <Icon name="box" />
        </span>
        <span className="flex-1">
          <span className="block text-body-strong">{title}</span>
          {meta && <span className="block text-caption text-text-muted">{meta}</span>}
        </span>
        <span className={cx(!open && "-rotate-90")}>
          <Icon name="chevron-down" />
        </span>
      </button>
      {open && (
        <pre className="overflow-x-auto border-t border-border px-4 py-3 font-mono text-code" tabIndex={0}>
          {lines.map((line, i) => (
            <span key={i} className="block">
              {line.time && <span className="text-text-muted">[{line.time}] </span>}
              <span className={tags[line.tag]}>[{line.tag}] </span>
              {line.text}
            </span>
          ))}
          {status && <span className={cx("mt-1 block", failed ? "text-danger-text" : "text-success-text")}>{status}</span>}
        </pre>
      )}
    </div>
  );
}
