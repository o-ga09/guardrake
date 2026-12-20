import type { ProgressStep } from "@/lib/api/schemas";
import { cx } from "./cx";
import { Icon } from "./Icon";

/** 実行中の進み具合。完了・実行中・未着手・失敗をひと目で区別できる TODO リスト。 */
export function ProgressList({ steps }: { steps: ProgressStep[] }) {
  return (
    <ol aria-label="進捗" className="flex flex-col gap-2">
      {steps.map((step) => (
        <li
          key={step.label}
          aria-current={step.state === "active" ? "step" : undefined}
          className={cx(
            "flex items-center gap-3 text-sm",
            step.state === "pending" && "text-text-muted",
            step.state === "failed" && "text-danger-text",
          )}
        >
          <Marker state={step.state} />
          <span className={cx(step.state === "done" && "text-text-muted line-through")}>{step.label}</span>
          <span className="sr-only">{stateLabels[step.state]}</span>
        </li>
      ))}
    </ol>
  );
}

const stateLabels: Record<ProgressStep["state"], string> = {
  done: "完了",
  active: "実行中",
  pending: "未着手",
  failed: "失敗",
};

function Marker({ state }: { state: ProgressStep["state"] }) {
  const base = "flex size-5 shrink-0 items-center justify-center rounded-full border transition-colors duration-300";
  switch (state) {
    case "done":
      return (
        <span className={cx(base, "border-primary-text bg-primary-text text-surface")}>
          <Icon name="check" small />
        </span>
      );
    case "active":
      return (
        <span className={cx(base, "border-transparent")}>
          <span className="size-4 rounded-full border-2 border-border border-t-primary-text motion-safe:animate-spin" />
        </span>
      );
    case "failed":
      return (
        <span className={cx(base, "border-danger-text text-danger-text")}>
          <Icon name="close" small />
        </span>
      );
    default:
      return <span className={cx(base, "border-border")} />;
  }
}
