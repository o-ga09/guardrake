"use client";

import { useEffect, useId, useRef, type ReactNode } from "react";

export function Dialog({ open, title, onClose, children }: { open: boolean; title: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();

  useEffect(() => {
    const dialog = ref.current;
    if (open && !dialog?.open) dialog?.showModal();
    if (!open && dialog?.open) dialog.close();
  }, [open]);

  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      onClose={onClose}
      className="m-auto w-full max-w-dialog rounded-lg border border-border bg-surface-raised p-6 text-text shadow-md backdrop:bg-bg/80"
    >
      {open && (
        <div className="flex flex-col gap-4">
          <h2 id={titleId} className="text-title-md">
            {title}
          </h2>
          {children}
        </div>
      )}
    </dialog>
  );
}
