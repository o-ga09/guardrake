import Link from "next/link";
import type { ButtonHTMLAttributes, ReactNode } from "react";
import { cx } from "./cx";
import { Icon, type IconName } from "./Icon";

/** success の塗りは承認にだけ使う(01-common.md)。 */
export type Variant = "primary" | "success" | "secondary" | "danger" | "ghost";

const variants: Record<Variant, string> = {
  primary: "border-transparent bg-primary text-on-primary enabled:hover:brightness-110",
  success: "border-transparent bg-success-fill text-on-success enabled:hover:brightness-110",
  secondary: "border-border-control text-text enabled:hover:bg-surface-raised",
  danger: "border-danger-text bg-danger-tint text-danger-text enabled:hover:brightness-110",
  ghost: "border-transparent text-text-muted enabled:hover:bg-surface-raised",
};

const buttonClass = (variant: Variant, small?: boolean) =>
  cx(
    "inline-flex items-center justify-center gap-2 border text-body-strong whitespace-nowrap",
    "disabled:cursor-not-allowed disabled:opacity-45",
    small ? "h-control-sm rounded-sm px-3" : "h-control rounded-md px-4",
    variants[variant],
  );

type Props = Omit<ButtonHTMLAttributes<HTMLButtonElement>, "className" | "style"> & {
  variant?: Variant;
  small?: boolean;
  icon?: IconName;
  children: ReactNode;
};

export function Button({ variant = "secondary", small, icon, children, type = "button", ...rest }: Props) {
  return (
    <button type={type} className={buttonClass(variant, small)} {...rest}>
      {icon && <Icon name={icon} small={small} />}
      {children}
    </button>
  );
}

export function ButtonLink({
  href,
  variant = "secondary",
  small,
  icon,
  external,
  children,
}: {
  href: string;
  variant?: Variant;
  small?: boolean;
  icon?: IconName;
  external?: boolean;
  children: ReactNode;
}) {
  return (
    <Link
      href={href}
      className={buttonClass(variant, small)}
      {...(external ? { target: "_blank", rel: "noreferrer" } : {})}
    >
      {icon && <Icon name={icon} small={small} />}
      {children}
    </Link>
  );
}
