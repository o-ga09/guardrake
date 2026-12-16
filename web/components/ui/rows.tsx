import type { ReactNode } from "react";
import { Icon, type IconName } from "./Icon";

export function IntegrationRow({ icon, label, name, detail }: { icon: IconName; label?: string; name: string; detail?: string }) {
  return (
    <div className="flex items-start gap-3">
      <span className="grid size-nav shrink-0 place-items-center rounded-md border border-border bg-surface">
        <Icon name={icon} />
      </span>
      <div className="min-w-0 break-words">
        {label && <div className="text-caption text-text-muted">{label}</div>}
        <div className="text-body-strong">{name}</div>
        {detail && <div className="text-body-sm text-text-muted">{detail}</div>}
      </div>
    </div>
  );
}

export function FileChangeRow({ path, added, removed }: { path: string; added: number; removed: number }) {
  return (
    <div className="flex items-center gap-3 py-1">
      <span className="text-text-muted">
        <Icon name="file" />
      </span>
      <span className="min-w-0 flex-1 truncate font-mono text-code" title={path}>
        {path}
      </span>
      <span className="font-mono text-code text-success-text">+{added}</span>
      <span className="font-mono text-code text-danger-text">-{removed}</span>
    </div>
  );
}

/** 名前と値の組。 */
export function KeyValue({ items }: { items: { label: string; value: ReactNode }[] }) {
  return (
    <dl className="flex flex-col gap-2">
      {items.map((item) => (
        <div key={item.label} className="flex flex-wrap items-baseline justify-between gap-2">
          <dt className="text-body-sm text-text-muted">{item.label}</dt>
          <dd className="min-w-0 text-body-sm break-words">{item.value}</dd>
        </div>
      ))}
    </dl>
  );
}

/** 説明と操作を左右に置く設定の行。 */
export function SettingRow({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border py-3 last:border-b-0">
      <div className="min-w-0 flex-1 basis-column">
        <p className="text-body-strong">{title}</p>
        {description && <p className="text-body-sm text-text-muted">{description}</p>}
      </div>
      <div className="flex items-center gap-3">{children}</div>
    </div>
  );
}

/** 表の行頭に置く、アイコンつきの名前。 */
export function NameCell({ icon, children }: { icon: IconName; children: string }) {
  return (
    <span className="flex items-center gap-3 text-body-strong">
      <span className="grid size-control shrink-0 place-items-center rounded-md border border-border bg-surface">
        <Icon name={icon} small />
      </span>
      {children}
    </span>
  );
}
