import Link from "next/link";
import type { ReactNode } from "react";
import { cx } from "./cx";

const headings = {
  xl: "text-title-xl",
  lg: "text-title-lg",
  md: "text-title-md",
};

export function Heading({ level = 2, size = "md", children }: { level?: 1 | 2 | 3; size?: keyof typeof headings; children: ReactNode }) {
  const Tag = `h${level}` as const;
  return <Tag className={headings[size]}>{children}</Tag>;
}

const variants = {
  body: "text-body",
  strong: "text-body-strong",
  sm: "text-body-sm",
  caption: "text-caption",
  code: "font-mono text-code break-all",
};

const tones = { default: "", muted: "text-text-muted", danger: "text-danger-text", success: "text-success-text" };

export function Text({
  variant = "body",
  tone = "default",
  block,
  children,
}: {
  variant?: keyof typeof variants;
  tone?: keyof typeof tones;
  block?: boolean;
  children: ReactNode;
}) {
  const Tag = block ? "p" : "span";
  return <Tag className={cx(variants[variant], tones[tone])}>{children}</Tag>;
}

export function Code({ children }: { children: ReactNode }) {
  return <code className="font-mono text-code-sm break-all">{children}</code>;
}

export function TextLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Link href={href} className="text-primary-text underline">
      {children}
    </Link>
  );
}

export function List({ ordered, items }: { ordered?: boolean; items: string[] }) {
  const Tag = ordered ? "ol" : "ul";
  return (
    <Tag className={cx("pl-6 text-body", ordered ? "list-decimal" : "list-disc")}>
      {items.map((item) => (
        <li key={item}>{item}</li>
      ))}
    </Tag>
  );
}
