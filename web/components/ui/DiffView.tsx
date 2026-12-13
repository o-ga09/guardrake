import { cx } from "./cx";

function rowClass(line: string) {
  if (line.startsWith("+")) return "bg-success-tint text-success-text";
  if (line.startsWith("-")) return "bg-danger-tint text-danger-text";
  if (line.startsWith("@@")) return "text-primary-text";
  return "";
}

export function DiffView({ file, lines }: { file: string; lines: string[] }) {
  return (
    <figure className="min-w-0 overflow-hidden rounded-md border border-border bg-surface-sunken">
      <figcaption className="border-b border-border bg-surface-raised px-4 py-2 font-mono text-code-sm">
        git diff — {file}
      </figcaption>
      <pre className="overflow-x-auto py-2 font-mono text-code" tabIndex={0}>
        {lines.map((line, i) => (
          <span key={i} className={cx("block w-max min-w-full px-4", rowClass(line))}>
            {line}
          </span>
        ))}
      </pre>
    </figure>
  );
}
