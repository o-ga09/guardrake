import type { ReactNode } from "react";
import { Icon, type IconName } from "./Icon";
import { cx } from "./cx";

export function Card({
  title,
  large,
  description,
  action,
  children,
}: {
  title?: string;
  large?: boolean;
  description?: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="flex min-w-0 flex-col gap-3 rounded-lg border border-border bg-surface-raised p-5 shadow-sm">
      {(title || action) && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            {title && <h2 className={large ? "text-title-lg" : "text-title-md"}>{title}</h2>}
            {description && <p className="text-body-sm text-text-muted">{description}</p>}
          </div>
          {action}
        </div>
      )}
      {children}
    </section>
  );
}

const statTones = {
  success: "text-success-text",
  warning: "text-warning-text",
  info: "text-primary-text",
};

export function StatCard({
  label,
  value,
  caption,
  icon,
  tone = "info",
}: {
  label: string;
  value: string;
  caption?: string;
  icon?: IconName;
  tone?: keyof typeof statTones;
}) {
  return (
    <section className="flex flex-col gap-1 rounded-lg border border-border bg-surface-raised p-5">
      <h2 className="flex items-center gap-2 text-body text-text-muted">
        {icon && (
          <span className={cx(statTones[tone])}>
            <Icon name={icon} />
          </span>
        )}
        {label}
      </h2>
      <p className="text-title-xl">{value}</p>
      {caption && <p className="text-body-sm text-text-muted">{caption}</p>}
    </section>
  );
}
