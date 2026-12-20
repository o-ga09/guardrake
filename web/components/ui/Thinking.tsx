/** 返答を待っているあいだの表示。段階は出さない。 */
export function Thinking({ label = "考えています…" }: { label?: string }) {
  return (
    <span role="status" className="flex items-center gap-2 text-sm text-text-muted">
      <span className="size-4 rounded-full border-2 border-border border-t-primary-text motion-safe:animate-spin" />
      {label}
    </span>
  );
}
