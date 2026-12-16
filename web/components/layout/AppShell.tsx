"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import type { ReactNode } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { useDashboard, useSession } from "@/lib/api/hooks";
import { signOut } from "@/lib/auth";
import { authEnabled } from "@/lib/config";
import { Button } from "../ui/Button";
import { cx } from "../ui/cx";
import { Icon, type IconName } from "../ui/Icon";

const nav: { href: string; label: string; icon: IconName }[] = [
  { href: "/", label: "ダッシュボード", icon: "grid" },
  { href: "/tasks", label: "チャット", icon: "chat" },
  { href: "/triggers", label: "トリガー", icon: "bolt" },
  { href: "/artifacts", label: "Artifact", icon: "file" },
  { href: "/autofix", label: "PR 自動修正", icon: "refresh" },
  { href: "/sandbox", label: "サンドボックス設定", icon: "box" },
  { href: "/integrations", label: "連携", icon: "link" },
  { href: "/security", label: "セキュリティガード", icon: "shield" },
  { href: "/settings", label: "設定", icon: "gear" },
];

/** タスクの画面(一覧、新規、詳細)では「チャット」を選択中にする。 */
export function currentNav(pathname: string) {
  if (nav.some((n) => n.href === pathname)) return pathname;
  return pathname.startsWith("/tasks/") ? "/tasks" : pathname;
}

const searchSchema = z.object({ q: z.string().trim().max(100) });

function Search({ label }: { label: string }) {
  const router = useRouter();
  const { register, handleSubmit } = useForm({ resolver: zodResolver(searchSchema), defaultValues: { q: "" } });
  return (
    <form
      role="search"
      onSubmit={handleSubmit(({ q }) => router.push(`/tasks?q=${encodeURIComponent(q)}`))}
      className="flex h-control w-aside max-w-full items-center gap-2 rounded-md border border-border-control bg-bg px-3 text-text-muted"
    >
      <Icon name="search" small />
      <input type="search" aria-label={label} placeholder={`${label}を検索…`} className="min-w-0 flex-1 bg-transparent text-body-sm text-text" {...register("q")} />
    </form>
  );
}

export function AppShell({
  title,
  description,
  chat,
  breadcrumb,
  aside,
  footer,
  children,
}: {
  title: string;
  description?: string;
  /** チャット画面は検索の対象が違い、稼働バッジを出さない。 */
  chat?: boolean;
  breadcrumb?: string;
  /** 右ペイン(セッションコンテキスト) */
  aside?: ReactNode;
  /** 本文の下端に固定する入力欄 */
  footer?: ReactNode;
  children: ReactNode;
}) {
  const pathname = usePathname();
  const current = currentNav(pathname);
  const { data: session } = useSession();
  const awaiting = useDashboard().data?.awaiting.length ?? 0;

  return (
    <div className="flex min-h-screen flex-col">
      <header className="flex min-h-header flex-wrap items-center border-b border-border bg-surface">
        <div className="flex h-header w-sidebar flex-none items-center gap-3 border-r border-border px-5">
          <span className="text-primary-text">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.75} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="size-8">
              <path d="M12 3l8 3v6c0 4.5-3.2 7.6-8 9-4.8-1.4-8-4.5-8-9V6z" />
              <path d="M9.5 10l2.5 2-2.5 2M13.5 14.5h2" />
            </svg>
          </span>
          <p className="text-title-md tracking-wide">AGENT SANDBOX</p>
        </div>
        <div className="min-w-0 flex-1 basis-column px-8 py-1">
          <h1 className="text-title-lg">{title}</h1>
          {description && <p className="text-body-sm text-text-muted">{description}</p>}
        </div>
        <div className="ml-auto flex flex-wrap items-center gap-4 px-6 py-2">
          <Search label={chat ? "チャット、リポジトリ、タスク" : "タスク、ログ、PR"} />
          <Link
            href="/tasks?status=awaiting_approval"
            aria-label={awaiting > 0 ? `承認待ちの通知 ${awaiting} 件を開く` : "承認待ちの通知を開く"}
            className="relative grid size-control place-items-center rounded-md hover:bg-surface-raised"
          >
            <Icon name="bell" />
            {awaiting > 0 && <span aria-hidden="true" className="absolute top-1.5 right-1.5 size-2 rounded-pill border-2 border-surface bg-primary box-content" />}
          </Link>
        </div>
      </header>

      <div className="flex flex-1 flex-wrap items-stretch">
        <nav aria-label="メインメニュー" className="flex w-sidebar grow flex-col gap-1 border-r border-border bg-surface p-4 md:grow-0">
          {nav.map((item) => (
            <Link
              key={item.href}
              href={item.href}
              aria-current={current === item.href ? "page" : undefined}
              className={cx(
                "flex h-nav items-center gap-3 rounded-md px-3 text-body",
                current === item.href ? "bg-primary-tint text-primary-text" : "hover:bg-surface-raised",
              )}
            >
              <Icon name={item.icon} />
              <span className="truncate">{item.label}</span>
            </Link>
          ))}
          <div className="mt-3 border-t border-border pt-3">
            <p className="px-3 text-caption text-text-muted">接続リポジトリ</p>
            {session?.repositories.map((repo) => (
              <Link
                key={repo.name}
                href={`/tasks?repo=${encodeURIComponent(repo.name)}`}
                className="flex h-nav items-center gap-3 rounded-md px-3 font-mono text-code hover:bg-surface-raised"
              >
                <Icon name="branch" small />
                <span className="truncate">{repo.name}</span>
              </Link>
            ))}
          </div>
          {session && (
            <div className="mt-auto flex flex-col gap-3 border-t border-border pt-3">
              <div className="flex items-center gap-3 px-3">
                <span aria-hidden="true" className="grid size-control flex-none place-items-center rounded-pill bg-violet-tint text-caption text-violet-text">
                  {session.user.initials}
                </span>
                <span className="min-w-0">
                  <span className="block truncate text-body-strong">{session.user.name}</span>
                  <span className="block truncate text-caption text-text-muted">管理者 ・ {session.region}</span>
                </span>
              </div>
              {authEnabled && (
                <Button small variant="ghost" onClick={() => void signOut()}>
                  サインアウト
                </Button>
              )}
            </div>
          )}
        </nav>

        <div className="flex min-w-0 grow-2 basis-main flex-col">
          <main className="flex min-w-0 flex-1 flex-col gap-4 p-6">
            {breadcrumb && (
              <nav aria-label="パンくず" className="flex gap-2 text-body text-text-muted">
                <Link href="/" className="hover:text-text">
                  ダッシュボード
                </Link>
                <span aria-hidden="true">/</span>
                <span aria-current="page">{breadcrumb}</span>
              </nav>
            )}
            {children}
          </main>
          {footer && <div className="sticky bottom-0 border-t border-border bg-bg px-6 py-4">{footer}</div>}
        </div>

        {aside && (
          <aside aria-label="セッションコンテキスト" className="flex w-aside grow flex-col gap-4 border-l border-border bg-surface p-6 xl:grow-0">
            {aside}
          </aside>
        )}
      </div>
    </div>
  );
}
