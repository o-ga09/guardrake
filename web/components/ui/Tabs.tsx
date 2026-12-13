"use client";

import { useId, useRef, type KeyboardEvent, type ReactNode } from "react";
import { cx } from "./cx";

export function Tabs<T extends string>({
  label,
  items,
  value,
  onChange,
  children,
}: {
  label: string;
  items: { id: T; label: string }[];
  value: T;
  onChange: (id: T) => void;
  children: ReactNode;
}) {
  const prefix = useId();
  const list = useRef<HTMLDivElement>(null);

  const onKeyDown = (e: KeyboardEvent) => {
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (!step) return;
    e.preventDefault();
    const next = (items.findIndex((i) => i.id === value) + step + items.length) % items.length;
    onChange(items[next].id);
    (list.current?.children[next] as HTMLElement).focus();
  };

  return (
    <div className="flex flex-col gap-3">
      <div ref={list} className="flex flex-wrap gap-1 border-b border-border" role="tablist" aria-label={label} onKeyDown={onKeyDown}>
        {items.map((item) => (
          <button
            key={item.id}
            id={`${prefix}-${item.id}`}
            type="button"
            role="tab"
            aria-selected={value === item.id}
            aria-controls={`${prefix}-panel`}
            tabIndex={value === item.id ? 0 : -1}
            onClick={() => onChange(item.id)}
            className={cx(
              "-mb-px rounded-t-sm border-b-2 px-4 py-2 text-body-strong",
              value === item.id
                ? "border-primary-text bg-primary-tint text-primary-text"
                : "border-transparent text-text-muted hover:text-text",
            )}
          >
            {item.label}
          </button>
        ))}
      </div>
      <div id={`${prefix}-panel`} role="tabpanel" aria-labelledby={`${prefix}-${value}`} className="flex flex-col gap-3">
        {children}
      </div>
    </div>
  );
}
