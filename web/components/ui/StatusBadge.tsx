import { statusLabels, type Tone } from "@/lib/format";
import type { TaskStatus } from "@/lib/api/schemas";
import { cx } from "./cx";

const tones: Record<Tone, string> = {
  success: "border-success-text/40 bg-success-tint text-success-text",
  danger: "border-danger-text/40 bg-danger-tint text-danger-text",
  warning: "border-warning-text/40 bg-warning-tint text-warning-text",
  info: "border-primary-text/40 bg-primary-tint text-primary-text",
  neutral: "border-text-muted/40 bg-surface-raised text-text-muted",
};

export function Badge({ tone = "neutral", dot, children }: { tone?: Tone; dot?: boolean; children: string }) {
  return (
    <span
      className={cx(
        "inline-flex h-badge items-center gap-2 rounded-pill border px-3 text-caption whitespace-nowrap",
        tones[tone],
      )}
    >
      {dot && <span className="size-dot rounded-pill bg-current" aria-hidden="true" />}
      {children}
    </span>
  );
}

export function StatusBadge({ status }: { status: TaskStatus }) {
  const { label, tone } = statusLabels[status];
  return (
    <Badge tone={tone} dot>
      {label}
    </Badge>
  );
}
