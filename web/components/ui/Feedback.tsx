import type { ReactNode } from "react";
import { Button } from "./Button";

export function Loading() {
  return (
    <p role="status" className="text-body text-text-muted">
      読み込んでいます…
    </p>
  );
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="py-4 text-body text-text-muted">{children}</p>;
}

export function ErrorMessage({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div role="alert" className="flex flex-wrap items-center gap-3 rounded-md border border-danger-text bg-danger-tint px-4 py-3">
      <p className="text-body text-danger-text">{message}</p>
      {onRetry && (
        <Button small onClick={onRetry}>
          再読み込みする
        </Button>
      )}
    </div>
  );
}

export function WarningMessage({ message, action }: { message: string; action?: ReactNode }) {
  return (
    <div role="status" className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-warning-text bg-warning-tint px-4 py-3">
      <p className="text-body text-warning-text">{message}</p>
      {action}
    </div>
  );
}
